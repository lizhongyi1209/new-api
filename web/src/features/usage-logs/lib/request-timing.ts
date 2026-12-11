/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { TFunction } from 'i18next'

import type {
  AsyncImageTimingRecord,
  LogOtherData,
  SyncRequestTimingRecord,
  VideoTaskTimingRecord,
} from '../types'

// Who owns the time of a stage. The color follows the owner so the bar tells
// client, gateway, upstream and storage time apart at a glance.
export type RequestTimingOwner =
  | 'client'
  | 'gateway'
  | 'transfer'
  | 'upstream'
  | 'storage'
  | 'finish'

export type RequestTimingStage = {
  key: string
  label: string
  owner: RequestTimingOwner
  seconds: number
  bytes?: number
  detail?: string
}

export type RequestTiming = {
  totalSeconds: number
  stages: RequestTimingStage[]
  storage?: string
  unmeasured: string[]
}

// Durations are shown in seconds: two decimals below 10 s, one below 100 s,
// minutes and seconds beyond that.
export function formatTimingSeconds(seconds: number): string {
  if (seconds < 10) return `${seconds.toFixed(2)} s`
  if (seconds < 100) return `${seconds.toFixed(1)} s`
  const minutes = Math.floor(seconds / 60)
  const rest = Math.round(seconds - minutes * 60)
  return `${minutes} min ${rest.toString().padStart(2, '0')} s`
}

const seconds = (milliseconds: number | undefined): number =>
  Math.max(0, milliseconds ?? 0) / 1000

export function storageLabel(t: TFunction, strategy?: string): string {
  switch (strategy) {
    case 'r2':
      return t('Global acceleration (R2)')
    case 'oss':
      return t('Domestic acceleration (OSS)')
    case 'local_temp':
    case 'local_temp_cf':
    case 'local_temp_esa':
      return t('Temporary storage')
    default:
      return strategy ?? ''
  }
}

function addStorageStages(
  t: TFunction,
  stages: RequestTimingStage[],
  record: {
    output_bytes?: number
    output_download_ms?: number
    output_upload_ms?: number
  },
  storage: string | undefined,
  kind: 'image' | 'video'
) {
  if (seconds(record.output_download_ms) > 0) {
    stages.push({
      key: 'output_download',
      label:
        kind === 'video'
          ? t('Download video from upstream')
          : t('Download image from upstream'),
      owner: 'storage',
      seconds: seconds(record.output_download_ms),
      bytes: record.output_bytes,
    })
  }
  if (record.output_upload_ms != null) {
    stages.push({
      key: 'output_upload',
      label:
        kind === 'video'
          ? t('Upload video to storage')
          : t('Upload image to storage'),
      owner: 'storage',
      seconds: seconds(record.output_upload_ms),
      bytes: record.output_bytes,
      detail: storage ? storageLabel(t, storage) : undefined,
    })
  }
}

function sumSeconds(stages: RequestTimingStage[]): number {
  return stages.reduce((total, stage) => total + stage.seconds, 0)
}

function fromSyncRequest(
  t: TFunction,
  record: SyncRequestTimingRecord,
  isStream: boolean
): RequestTiming {
  const stages: RequestTimingStage[] = []
  stages.push({
    key: 'client',
    label: t('Client upload'),
    owner: 'client',
    seconds: seconds(record.client_body_receive_ms),
    bytes: record.client_request_bytes,
    detail: t('Request headers received to request body received'),
  })
  stages.push({
    key: 'gateway',
    label: t('Gateway processing'),
    owner: 'gateway',
    seconds: seconds(record.local_request_ms),
    detail: t('Authentication, channel selection, pre-charge, conversion'),
  })
  const connection = seconds(record.upstream_connection_ms)
  const write = seconds(record.upstream_request_write_ms)
  stages.push({
    key: 'send',
    label: t('Send to upstream'),
    owner: 'transfer',
    seconds: connection + write,
    bytes: record.upstream_request_bytes,
    detail:
      connection > 0.0005
        ? t('Connect {{connect}} s + upload {{upload}} s', {
            connect: connection.toFixed(2),
            upload: write.toFixed(2),
          })
        : t('Reused connection'),
  })
  const wait = seconds(record.upstream_wait_ms)
  stages.push({
    key: 'wait',
    label: isStream ? t('Upstream first byte') : t('Upstream processing'),
    owner: 'upstream',
    seconds: wait,
    detail: t('Request sent to first upstream byte'),
  })
  const header = seconds(record.upstream_response_header_ms)
  const output = Math.max(
    0,
    seconds(record.upstream_total_ms) - connection - write - wait - header
  )
  stages.push({
    key: 'receive',
    label: isStream ? t('Upstream streaming output') : t('Receive upstream result'),
    owner: isStream ? 'upstream' : 'transfer',
    seconds: header + output,
    bytes: record.upstream_response_bytes,
  })
  addStorageStages(t, stages, record, record.output_storage, 'image')
  const storageSeconds =
    seconds(record.output_download_ms) + seconds(record.output_upload_ms)
  if (!isStream) {
    stages.push({
      key: 'response',
      label: t('Process response'),
      owner: 'gateway',
      seconds: Math.max(0, seconds(record.local_response_ms) - storageSeconds),
    })
  }
  stages.push({
    key: 'reply',
    label: t('Write to client'),
    owner: 'finish',
    seconds: seconds(record.downstream_write_ms),
    bytes: record.downstream_response_bytes,
    detail: isStream
      ? t('Overlaps upstream output; a large value means the client reads slowly')
      : undefined,
  })
  const counted = sumSeconds(stages) - (isStream ? seconds(record.downstream_write_ms) : 0)
  const total = record.total_ms ? seconds(record.total_ms) : counted
  stages.push({
    key: 'finish',
    label: t('Settlement and logging'),
    owner: 'finish',
    seconds: Math.max(0, total - counted),
  })
  const attempts = record.upstream_attempts ?? 1
  if (attempts > 1) {
    stages[3].detail = t('{{count}} upstream attempts, retries included', {
      count: attempts,
    })
  }
  return {
    totalSeconds: Math.max(total, counted),
    stages,
    storage: record.output_storage,
    unmeasured: [t('Network time before the request reached the server')],
  }
}

function fromAsyncImage(
  t: TFunction,
  record: AsyncImageTimingRecord,
  storage?: string
): RequestTiming {
  const stages: RequestTimingStage[] = [
    {
      key: 'client',
      label: t('Client upload'),
      owner: 'client',
      seconds: seconds(record.client_body_receive_ms),
      bytes: record.client_request_bytes,
      detail: t('Request headers received to request body received'),
    },
    {
      key: 'gateway',
      label: t('Gateway accepts the task'),
      owner: 'gateway',
      seconds: seconds(record.local_request_ms),
      detail: t('Authentication, pre-charge, task creation, logging'),
    },
  ]
  const inputSeconds =
    seconds(record.input_download_ms) +
    seconds(record.input_decode_ms) +
    seconds(record.input_storage_write_ms)
  if (inputSeconds > 0) {
    stages.push({
      key: 'input',
      label: t('Prepare reference images'),
      owner: 'gateway',
      seconds: inputSeconds,
      bytes: record.input_bytes,
    })
  }
  const connection = seconds(record.upstream_connection_ms)
  stages.push({
    key: 'send',
    label: t('Send to upstream'),
    owner: 'transfer',
    seconds: connection + seconds(record.upstream_request_write_ms),
    bytes: record.upstream_request_bytes,
    detail: connection > 0.0005 ? undefined : t('Reused connection'),
  })
  stages.push({
    key: 'wait',
    label: t('Upstream generation'),
    owner: 'upstream',
    seconds: seconds(record.upstream_wait_ms),
    detail: t('Request sent to first upstream byte'),
  })
  stages.push({
    key: 'receive',
    label: t('Receive upstream result'),
    owner: 'transfer',
    seconds:
      seconds(record.upstream_response_header_ms) +
      seconds(record.upstream_response_read_ms),
    bytes: record.upstream_response_bytes,
  })
  addStorageStages(t, stages, record, storage, 'image')
  return {
    totalSeconds: sumSeconds(stages),
    stages,
    storage,
    unmeasured: [
      t('Network time before the request reached the server'),
      t('Time until the client polls the result'),
    ],
  }
}

function fromVideoTask(
  t: TFunction,
  record: VideoTaskTimingRecord,
  finishedAtSeconds?: number
): RequestTiming {
  const client = seconds(record.client_body_receive_ms)
  const submit = seconds(record.upstream_submit_ms)
  const gateway = Math.max(0, seconds(record.submit_total_ms) - client - submit)
  const readyAt =
    record.result_ready_at_ms ||
    (finishedAtSeconds ? finishedAtSeconds * 1000 : 0)
  const stages: RequestTimingStage[] = [
    {
      key: 'client',
      label: t('Client upload'),
      owner: 'client',
      seconds: client,
      bytes: record.client_request_bytes,
    },
    {
      key: 'gateway',
      label: t('Gateway processing'),
      owner: 'gateway',
      seconds: gateway,
    },
    {
      key: 'submit',
      label: t('Upstream accepts the task'),
      owner: 'transfer',
      seconds: submit,
      detail: t('Upload request and receive the task ID'),
    },
  ]
  if (readyAt && record.submitted_at_ms) {
    stages.push({
      key: 'generate',
      label: t('Upstream queue and generation'),
      owner: 'upstream',
      seconds: seconds(readyAt - record.submitted_at_ms),
      detail: t('Task submitted to result found by polling, polling delay included'),
    })
  }
  addStorageStages(t, stages, record, record.output_storage, 'video')
  return {
    totalSeconds: sumSeconds(stages),
    stages,
    storage: record.output_storage,
    unmeasured: [
      t('Network time before the request reached the server'),
      t('Time until the client polls the result'),
    ],
  }
}

// buildRequestTiming turns whichever timing record a log carries into the
// stages shown in the log details. It returns null for logs without one.
export function buildRequestTiming(
  t: TFunction,
  other: LogOtherData | null | undefined,
  options: { isStream: boolean; finishedAt?: number }
): RequestTiming | null {
  const adminInfo = other?.admin_info
  if (!adminInfo) return null
  if (adminInfo.video_timing) {
    return fromVideoTask(t, adminInfo.video_timing, options.finishedAt)
  }
  if (adminInfo.generate_image_timing) {
    return fromAsyncImage(
      t,
      adminInfo.generate_image_timing,
      adminInfo.generate_image_timing.output_storage
    )
  }
  if (adminInfo.responses_timing) {
    return fromSyncRequest(t, adminInfo.responses_timing, options.isStream)
  }
  return null
}

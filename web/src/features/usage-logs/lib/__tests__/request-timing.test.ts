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
import { describe, expect, it } from 'vitest'

import type { LogOtherData } from '../../types'
import { buildRequestTiming, formatTimingSeconds } from '../request-timing'

const t = ((key: string) => key) as unknown as TFunction

const stageSeconds = (other: LogOtherData, isStream = false) =>
  Object.fromEntries(
    (buildRequestTiming(t, other, { isStream })?.stages ?? []).map((s) => [
      s.key,
      Number(s.seconds.toFixed(2)),
    ])
  )

describe('buildRequestTiming', () => {
  it('splits an async image task into upload, generation and storage', () => {
    // Figures from a production Gemini image log (2026-12-11).
    const other = {
      admin_info: {
        generate_image_timing: {
          client_request_bytes: 607638,
          client_body_receive_ms: 1082.25,
          local_request_ms: 1498.11,
          upstream_connection_ms: 0.02,
          upstream_request_write_ms: 0.32,
          upstream_wait_ms: 31744.29,
          upstream_response_header_ms: 0.03,
          upstream_response_read_ms: 19.66,
          output_bytes: 2121714,
          output_upload_ms: 33221.21,
          output_storage: 'oss',
        },
      },
    } as LogOtherData

    const timing = buildRequestTiming(t, other, { isStream: false })

    expect(stageSeconds(other)).toEqual({
      client: 1.08,
      gateway: 1.5,
      send: 0,
      wait: 31.74,
      receive: 0.02,
      output_upload: 33.22,
    })
    expect(timing?.storage).toBe('oss')
    expect(timing?.totalSeconds).toBeCloseTo(67.58, 1)
  })

  it('derives video generation time from submission to the result', () => {
    const other = {
      admin_info: {
        video_timing: {
          client_body_receive_ms: 300,
          upstream_submit_ms: 900,
          submit_total_ms: 1250,
          submitted_at_ms: 1_000_000,
          result_ready_at_ms: 1_182_000,
          output_storage: 'r2',
          output_bytes: 40_000_000,
          output_download_ms: 6400,
          output_upload_ms: 3200,
        },
      },
    } as LogOtherData

    expect(stageSeconds(other)).toEqual({
      client: 0.3,
      gateway: 0.05,
      submit: 0.9,
      generate: 182,
      output_download: 6.4,
      output_upload: 3.2,
    })
  })

  it('keeps settlement as the time no other stage covers', () => {
    const other = {
      admin_info: {
        responses_timing: {
          client_body_receive_ms: 100,
          local_request_ms: 50,
          upstream_total_ms: 5000,
          upstream_connection_ms: 0,
          upstream_request_write_ms: 10,
          upstream_wait_ms: 1500,
          downstream_write_ms: 40,
          total_ms: 5300,
        },
      },
    } as LogOtherData

    const seconds = stageSeconds(other, true)
    expect(seconds.receive).toBe(3.49)
    expect(seconds.finish).toBe(0.15)
  })

  it('returns null for logs without a timing record', () => {
    expect(buildRequestTiming(t, {} as LogOtherData, { isStream: false })).toBeNull()
  })
})

describe('formatTimingSeconds', () => {
  it('shows seconds, switching to minutes past 100 s', () => {
    expect(formatTimingSeconds(0.123)).toBe('0.12 s')
    expect(formatTimingSeconds(38.64)).toBe('38.6 s')
    expect(formatTimingSeconds(182)).toBe('3 min 02 s')
  })
})

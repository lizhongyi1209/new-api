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

/** Outcome of one probe run, also used for each cell of the hourly strip. */
export type ProbeRunStatus =
  | 'success'
  | 'retried_success'
  | 'failed'
  | 'running'
  | 'idle'

export type ReasoningEffort =
  | 'none'
  | 'minimal'
  | 'low'
  | 'medium'
  | 'high'
  | 'xhigh'

export type ProbeTarget = {
  /** Stable identity of the target row. */
  id: string
  model: string
  /** Pinned channel id; null means normal routing. */
  channel_id: number | null
  /** Empty leaves the model default. */
  reasoning_effort: ReasoningEffort | ''
  /** Request format; empty picks the native Gemini API for gemini models. */
  api_format: ApiFormat | ''
}

export type ApiFormat = 'responses' | 'gemini'

/** Editable fields, as sent to the API. */
export type ModelProbeInput = {
  name: string
  prompt: string
  targets: ProbeTarget[]
  interval_minutes: number
  /** Server-local "HH:mm"; "00:00" as the end means midnight. */
  window_start: string
  window_end: string
  concurrency: number
  timeout_seconds: number
  max_retries: number
  retention_days: number
}

export type ModelProbe = ModelProbeInput & {
  id: number
  enabled: boolean
  /** Unix seconds of the next scheduled round. */
  next_run_at: number
  /** A round is in progress. */
  running: boolean
}

export type ProbeRun = {
  id: number
  probe_id: number
  round_at: number
  target_id: string
  model: string
  channel_id: number
  channel_name: string
  reasoning_effort: ReasoningEffort | ''
  api_format: ApiFormat | ''
  status: Exclude<ProbeRunStatus, 'idle'>
  attempts: number
  latency_ms: number
  prompt_tokens: number
  completion_tokens: number
  reasoning_tokens: number
  /** Quota units; 500000 units are one yuan. */
  quota: number
  error: string
  has_html: boolean
  updated_at: number
}

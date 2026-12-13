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

export type ProbeTarget = {
  /** Stable identity of the target row. */
  id: string
  model: string
  /** Pinned channel id; null means normal routing. */
  channelId: number | null
  /** Reasoning effort sent upstream; null leaves the model default. */
  reasoningEffort: ReasoningEffort | null
}

export type ReasoningEffort =
  | 'none'
  | 'minimal'
  | 'low'
  | 'medium'
  | 'high'
  | 'xhigh'

export type ProbeSchedule = {
  intervalMinutes: number
  /** Local "HH:mm" when the daily window opens. */
  windowStart: string
  /** Local "HH:mm" when it closes; "00:00" means midnight at the end of the day. */
  windowEnd: string
}

export type ModelProbe = {
  id: number
  name: string
  prompt: string
  targets: ProbeTarget[]
  schedule: ProbeSchedule
  concurrency: number
  timeoutSeconds: number
  maxRetries: number
  retentionDays: number
}

export type ProbeRun = {
  id: string
  target: ProbeTarget
  channelName: string
  status: ProbeRunStatus
  latencySeconds?: number
  elapsedSeconds?: number
  promptTokens?: number
  completionTokens?: number
  /** Charged amount in CNY, retries included. */
  costCny?: number
  attempts?: number
  error?: string
  /** URL of the generated HTML; absent when no playable HTML was produced. */
  htmlUrl?: string
  /** Last 24 hours, oldest first. */
  hourly: ProbeRunStatus[]
}

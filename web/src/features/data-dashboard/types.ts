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
export type ModelKind = 'text' | 'image' | 'video'
export type PerfCategory = 'all' | ModelKind
export type RangePreset = '24h' | '7d' | '14d' | '30d' | 'custom'
export type Granularity = 'hour' | 'day' | 'week'
export type TrendMetric = 'quota' | 'count' | 'tokens'

export interface DashboardQuery {
  startTimestamp: number
  endTimestamp: number
  /** Minutes east of UTC. */
  tzOffset: number
}

export interface DashboardTotals {
  quota: number
  refund_quota: number
  count: number
  prompt_tokens: number
  completion_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  kind_quota: Record<ModelKind, number>
}

export interface DashboardPoint {
  ts: number
  kind: ModelKind
  quota: number
  count: number
  tokens: number
}

export interface DashboardShare {
  key: string
  name: string
  count: number
  quota: number
  /** Set on the entry that sums every share after the top ones. */
  others?: number
}

export interface DashboardDayModel {
  model_name: string
  kind: ModelKind
  count: number
  quota: number
  refund_quota: number
  prompt_tokens: number
  completion_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
}

export interface DashboardDay {
  date: string
  active_users?: number
  models: DashboardDayModel[]
}

export interface DashboardUserRank {
  user_id: number
  username: string
  count: number
  quota: number
  top_model: string
}

export interface DashboardData {
  totals: DashboardTotals
  previous: DashboardTotals
  points: DashboardPoint[]
  breakdowns: Record<string, DashboardShare[]>
  days: DashboardDay[]
  active_users?: number
  new_users?: number
  user_rank?: DashboardUserRank[]
}

export interface PerfStats {
  requests: number
  successes: number
  failures: number
  success_rate: number
  avg_latency_ms: number
  p90_latency_ms: number
  avg_ttft_ms: number
  p90_ttft_ms: number
  ttft_count: number
  throughput: number
}

export interface PerfModelStats extends PerfStats {
  model_name: string
  kind: ModelKind
}

export interface UserPerf {
  since: number
  totals: PerfStats
  models: PerfModelStats[]
}

export type FailureDim = 'reason' | 'model' | 'token' | 'user' | 'channel'

export interface FailureRow {
  key: string
  name: string
  /** Set when grouped by reason. */
  category?: string
  status?: number
  sample?: string
  /** The distinct messages of a reason, most frequent first. */
  variants?: { key: string; count: number }[]
  count: number
  refund_quota: number
  top_model?: string
  /** The main reason, when not grouped by reason. */
  top_category?: string
  top_status?: number
  /** Site-wide only. */
  users?: number
  last_at: number
  log_type: number
}

export interface FailureData {
  failures: number
  refund_quota: number
  previous_refund_quota: number
  affected_users?: number
  top_model?: { key: string; count: number }
  hourly: { ts: number; count: number }[]
  rows: FailureRow[]
  total_rows: number
  user_problems: { key: string; count: number }[]
}

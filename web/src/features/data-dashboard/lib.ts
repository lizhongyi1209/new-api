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
import type {
  DashboardData,
  DashboardPoint,
  DashboardQuery,
  DashboardTotals,
  Granularity,
  ModelKind,
  RangePreset,
  TrendMetric,
} from './types'

export const MODEL_KINDS: ModelKind[] = ['text', 'image', 'video']

export const KIND_COLORS: Record<ModelKind, string> = {
  text: '#3b82f6',
  image: '#8b5cf6',
  video: '#f59e0b',
}

const DAY_SECONDS = 86400

function pad(value: number) {
  return String(value).padStart(2, '0')
}

/** Local calendar date of a unix timestamp, as YYYY-MM-DD. */
export function localDate(ts: number): string {
  const date = new Date(ts * 1000)
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

/** MM-DD HH:mm in the browser's time zone. */
export function localDateTime(ts: number): string {
  const date = new Date(ts * 1000)
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/**
 * The query window of a preset: the last 24 hours, or whole local days ending
 * today for the day presets.
 */
export function presetQuery(
  preset: RangePreset,
  custom: { start?: Date; end?: Date },
  now = new Date()
): DashboardQuery {
  const tzOffset = -now.getTimezoneOffset()
  const endTimestamp = Math.floor(now.getTime() / 1000)
  if (preset === 'custom' && custom.start && custom.end) {
    return {
      startTimestamp: Math.floor(custom.start.getTime() / 1000),
      endTimestamp: Math.floor(custom.end.getTime() / 1000),
      tzOffset,
    }
  }
  if (preset === '24h' || preset === 'custom') {
    return {
      startTimestamp: endTimestamp - DAY_SECONDS,
      endTimestamp,
      tzOffset,
    }
  }
  const days = Number.parseInt(preset, 10)
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  start.setDate(start.getDate() - (days - 1))
  return {
    startTimestamp: Math.floor(start.getTime() / 1000),
    endTimestamp,
    tzOffset,
  }
}

export function defaultGranularity(query: DashboardQuery): Granularity {
  return query.endTimestamp - query.startTimestamp <= 2 * DAY_SECONDS
    ? 'hour'
    : 'day'
}

export interface TrendBucket {
  key: string
  label: string
  /** The local date the bucket starts on, for jumping to the day table. */
  date: string
  values: Record<ModelKind, number>
  total: number
}

function bucketOf(ts: number, granularity: Granularity) {
  const date = new Date(ts * 1000)
  if (granularity === 'hour') {
    return {
      key: String(ts - (ts % 3600)),
      label: `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:00`,
      date: localDate(ts),
    }
  }
  if (granularity === 'week') {
    const monday = new Date(date.getFullYear(), date.getMonth(), date.getDate())
    monday.setDate(monday.getDate() - ((monday.getDay() + 6) % 7))
    const key = localDate(Math.floor(monday.getTime() / 1000))
    return { key, label: key.slice(5), date: key }
  }
  const key = localDate(ts)
  return { key, label: key.slice(5), date: key }
}

function pointValue(point: DashboardPoint, metric: TrendMetric) {
  if (metric === 'count') return point.count
  if (metric === 'tokens') return point.tokens
  return point.quota
}

/** Groups hourly points into buckets, empty buckets included. */
export function buildTrend(
  points: DashboardPoint[],
  query: DashboardQuery,
  granularity: Granularity,
  metric: TrendMetric
): TrendBucket[] {
  const buckets = new Map<string, TrendBucket>()
  const step = granularity === 'hour' ? 3600 : DAY_SECONDS
  for (let ts = query.startTimestamp; ts <= query.endTimestamp; ts += step) {
    const bucket = bucketOf(ts, granularity)
    if (!buckets.has(bucket.key)) {
      buckets.set(bucket.key, {
        ...bucket,
        values: { text: 0, image: 0, video: 0 },
        total: 0,
      })
    }
  }
  for (const point of points) {
    const info = bucketOf(point.ts, granularity)
    let bucket = buckets.get(info.key)
    if (!bucket) {
      bucket = { ...info, values: { text: 0, image: 0, video: 0 }, total: 0 }
      buckets.set(info.key, bucket)
    }
    const value = pointValue(point, metric)
    bucket.values[point.kind] += value
    bucket.total += value
  }
  return [...buckets.values()].sort((a, b) => a.key.localeCompare(b.key))
}

/** Percentage change against the previous period; null when undefined. */
export function changeRatio(current: number, previous: number): number | null {
  if (previous <= 0) return null
  return (current - previous) / previous
}

export function totalTokens(totals: DashboardTotals) {
  return (
    totals.prompt_tokens +
    totals.completion_tokens +
    totals.cache_read_tokens +
    totals.cache_creation_tokens
  )
}

/** Share of input tokens served from cache. */
export function cacheHitRate(totals: DashboardTotals) {
  const input = totals.prompt_tokens + totals.cache_read_tokens
  return input > 0 ? totals.cache_read_tokens / input : 0
}

export function rangeMinutes(query: DashboardQuery) {
  return Math.max(1, (query.endTimestamp - query.startTimestamp) / 60)
}

export function formatDuration(ms: number): string {
  if (!ms) return '—'
  if (ms < 1000) return `${ms}ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`
  return `${Math.floor(ms / 60000)}m ${Math.round((ms % 60000) / 1000)}s`
}

export function formatPercent(ratio: number, digits = 1): string {
  return `${(ratio * 100).toFixed(digits)}%`
}

/** Green from 99%, amber from 97%, red below. */
export function successTone(rate: number): string {
  if (rate >= 0.99) return 'text-green-700 dark:text-green-400'
  if (rate >= 0.97) return 'text-amber-700 dark:text-amber-400'
  return 'text-red-700 dark:text-red-400'
}

/** Daily rows of the export, newest first. */
export function dashboardCsv(
  data: DashboardData,
  formatAmount: (quota: number) => string
): string {
  const header = [
    'date',
    'requests',
    'input_tokens',
    'output_tokens',
    'cache_tokens',
    'refund',
    'cost',
  ]
  const lines = [header.join(',')]
  for (const day of data.days) {
    const sum = (pick: (m: (typeof day.models)[number]) => number) =>
      day.models.reduce((total, m) => total + pick(m), 0)
    lines.push(
      [
        day.date,
        sum((m) => m.count),
        sum((m) => m.prompt_tokens),
        sum((m) => m.completion_tokens),
        sum((m) => m.cache_read_tokens + m.cache_creation_tokens),
        `"${formatAmount(sum((m) => m.refund_quota))}"`,
        `"${formatAmount(sum((m) => m.quota))}"`,
      ].join(',')
    )
  }
  return lines.join('\n')
}

/** The element id of the failures section, for the KPI card's link. */
export const FAILURES_SECTION_ID = 'dashboard-failures'

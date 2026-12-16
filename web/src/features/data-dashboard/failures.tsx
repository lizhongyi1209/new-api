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
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Skeleton } from '@/components/ui/skeleton'
import { formatBillAmount } from '@/features/wallet/lib/bill'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { useFailures } from './api'
import {
  changeRatio,
  FAILURES_SECTION_ID,
  formatPercent,
  localDateTime,
} from './lib'
import type {
  DashboardData,
  DashboardQuery,
  FailureData,
  FailureDim,
  FailureRow,
} from './types'
import { Figure, Panel, Segmented } from './ui'

const CATEGORY_LABELS: Record<string, string> = {
  moderation: 'Content safety block',
  no_output: 'Upstream returned no result',
  rate_limited: 'Upstream rate limited',
  timeout: 'Upstream timed out',
  unavailable: 'Upstream temporarily unavailable',
  upstream_error: 'Upstream error',
  upstream_rejected: 'Upstream rejected the request',
  upstream_quota: 'Upstream account quota low',
  task_failed: 'Task failed',
  user_model: 'Model not available in your group',
  user_params: 'Invalid parameters',
}

const COLLAPSED_ROWS = 7

function reasonTitle(
  t: (key: string) => string,
  category?: string,
  status?: number
) {
  const label = t(CATEGORY_LABELS[category ?? ''] ?? 'Other error')
  return status ? `${label} · ${status}` : label
}

/**
 * Failed calls ranked with their refunds. siteWide is the administrators'
 * view (original messages, users and channels); userId narrows it to one
 * user.
 */
export function FailuresPanel(props: {
  query: DashboardQuery
  data: DashboardData
  siteWide: boolean
  userId?: number
}) {
  const { t } = useTranslation()
  const [dim, setDim] = useState<FailureDim>('reason')
  const [expanded, setExpanded] = useState(false)
  const { data, isLoading } = useFailures(props.query, dim, props.userId)
  const dims: { value: FailureDim; label: string }[] = props.siteWide
    ? [
        { value: 'reason', label: t('By reason') },
        { value: 'model', label: t('By model') },
        { value: 'user', label: t('By user') },
        { value: 'channel', label: t('By channel') },
      ]
    : [
        { value: 'reason', label: t('By reason') },
        { value: 'model', label: t('By model') },
        { value: 'token', label: t('By API key') },
      ]
  const rows = data?.rows ?? []
  const shown = expanded ? rows : rows.slice(0, COLLAPSED_ROWS)
  const maxCount = rows[0]?.count ?? 0

  return (
    <Panel
      title={t('Failures and refunds')}
      aside={
        props.siteWide
          ? t('Failed calls and their refunds, for the period above')
          : t('Your failed calls; failed calls are refunded automatically')
      }
      actions={
        <Segmented
          label={t('Group by')}
          value={dim}
          onChange={(value) => {
            setDim(value)
            setExpanded(false)
          }}
          options={dims}
        />
      }
      id={FAILURES_SECTION_ID}
      className='scroll-mt-4'
    >
      {isLoading || !data ? (
        <Skeleton className='h-48 w-full' />
      ) : (
        <>
          <FailureFigures
            failures={data}
            data={props.data}
            query={props.query}
            siteWide={props.siteWide && !props.userId}
          />
          {rows.length === 0 ? (
            <p className='text-muted-foreground py-6 text-center text-sm'>
              {t('No failed calls in this period.')}
            </p>
          ) : (
            <div className='overflow-x-auto'>
              <table className='w-full min-w-[760px] border-collapse text-[12.5px]'>
                <thead>
                  <tr className='text-muted-foreground border-b text-left text-xs'>
                    <th className='px-2 py-2 font-semibold'>#</th>
                    <th className='px-2 py-2 font-semibold'>
                      {dim === 'reason'
                        ? t('Failure reason')
                        : dims.find((item) => item.value === dim)?.label}
                    </th>
                    <th className='px-2 py-2 font-semibold'>
                      {t('Occurrences')}
                    </th>
                    <th className='w-[120px] px-2 py-2 font-semibold'>
                      {t('Share')}
                    </th>
                    <th className='px-2 py-2 font-semibold'>{t('Refund')}</th>
                    <th className='px-2 py-2 font-semibold'>
                      {dim === 'reason' ? t('Main model') : t('Main reason')}
                    </th>
                    {props.siteWide && !props.userId && dim !== 'user' && (
                      <th className='px-2 py-2 font-semibold'>
                        {t('Users affected')}
                      </th>
                    )}
                    <th className='px-2 py-2 font-semibold'>
                      {t('Last seen')}
                    </th>
                    <th className='px-2 py-2' />
                  </tr>
                </thead>
                <tbody>
                  {shown.map((row, index) => (
                    <FailureTableRow
                      key={row.key}
                      row={row}
                      index={index}
                      dim={dim}
                      maxCount={maxCount}
                      query={props.query}
                      showUsers={
                        props.siteWide && !props.userId && dim !== 'user'
                      }
                    />
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {rows.length > COLLAPSED_ROWS && (
            <button
              type='button'
              className='cursor-pointer self-start text-xs text-blue-700 hover:underline dark:text-blue-400'
              onClick={() => setExpanded((value) => !value)}
            >
              {expanded
                ? t('Show less')
                : t('Show all {{count}}', { count: data.total_rows })}
            </button>
          )}
          {data.user_problems.length > 0 && (
            <div className='flex flex-wrap items-center gap-2 text-xs'>
              <span className='text-muted-foreground'>
                {t(
                  'Problems with the request itself, not counted as failures:'
                )}
              </span>
              {data.user_problems.map((problem) => (
                <span
                  key={problem.key}
                  className='bg-muted rounded-full px-2 py-0.5'
                >
                  {t(CATEGORY_LABELS[problem.key] ?? 'Other error')}{' '}
                  {formatNumber(problem.count)}
                </span>
              ))}
            </div>
          )}
        </>
      )}
    </Panel>
  )
}

function FailureFigures(props: {
  failures: FailureData
  data: DashboardData
  query: DashboardQuery
  siteWide: boolean
}) {
  const { t } = useTranslation()
  const { failures, data } = props
  const requests = data.totals.count
  const refundChange = changeRatio(
    failures.refund_quota,
    failures.previous_refund_quota
  )
  const refundNote =
    refundChange == null
      ? t('Returned to the balance automatically')
      : t('{{change}} on the previous period', {
          change: `${refundChange > 0 ? '+' : ''}${(refundChange * 100).toFixed(1)}%`,
        })
  const failureFigure = (
    <Figure
      label={t('Failures')}
      value={formatNumber(failures.failures)}
      note={t('{{rate}} of all requests', {
        rate: formatPercent(requests > 0 ? failures.failures / requests : 0),
      })}
      className='bg-orange-50 dark:bg-orange-950/40'
    />
  )
  const refundFigure = (
    <Figure
      label={t('Refunded')}
      value={formatBillAmount(failures.refund_quota)}
      note={refundNote}
      className='bg-orange-50 dark:bg-orange-950/40'
    />
  )

  if (!props.siteWide) {
    const top = failures.top_model
    const modelRequests = data.breakdowns.model?.find(
      (share) => share.key === top?.key
    )?.count
    let topNote: string | undefined
    if (top && modelRequests) {
      topNote = t('{{count}} failed · failure rate {{rate}}', {
        count: top.count,
        rate: formatPercent(top.count / modelRequests),
      })
    } else if (top) {
      topNote = t('{{count}} failed', { count: top.count })
    }
    return (
      <div className='grid grid-cols-1 gap-2.5 sm:grid-cols-3'>
        {failureFigure}
        {refundFigure}
        <Figure
          label={t('Model with the most failures')}
          value={top?.key ?? '—'}
          valueClass='text-[15px]'
          note={topNote}
          className='bg-orange-50 dark:bg-orange-950/40'
        />
      </div>
    )
  }

  const bars = failureBars(failures, props.query)
  const peak = Math.max(1, ...bars.map((bar) => bar.count))
  return (
    <div className='grid grid-cols-2 gap-2.5 lg:grid-cols-4'>
      {failureFigure}
      {refundFigure}
      <Figure
        label={t('Users affected')}
        value={formatNumber(failures.affected_users ?? 0)}
        note={t('of {{count}} active users', {
          count: formatNumber(data.active_users ?? 0),
        })}
        className='bg-orange-50 dark:bg-orange-950/40'
      />
      <div className='flex min-w-0 flex-col gap-1.5 rounded-lg bg-orange-50 px-3 py-2.5 dark:bg-orange-950/40'>
        <span className='text-muted-foreground text-[12.5px]'>
          {bars[0]?.daily ? t('Failures per day') : t('Failures per hour')}
        </span>
        <div
          className='flex h-9 items-end gap-px'
          role='img'
          aria-label={
            bars[0]?.daily ? t('Failures per day') : t('Failures per hour')
          }
        >
          {bars.map((bar) => (
            <div
              key={bar.ts}
              title={`${localDateTime(bar.ts)}  ${bar.count}`}
              className={cn(
                'min-w-0 flex-1 rounded-[1px]',
                bar.count > peak * 0.66 ? 'bg-orange-600' : 'bg-orange-300'
              )}
              style={{
                height: `${Math.max(6, (bar.count / peak) * 100)}%`,
                opacity: bar.count === 0 ? 0.25 : 1,
              }}
            />
          ))}
        </div>
      </div>
    </div>
  )
}

/** Hourly failure counts over the range; whole days past two days. */
function failureBars(failures: FailureData, query: DashboardQuery) {
  const daily = query.endTimestamp - query.startTimestamp > 2 * 86400
  const step = daily ? 86400 : 3600
  const offset = query.tzOffset * 60
  const bucketOf = (ts: number) => ts - ((((ts + offset) % step) + step) % step)
  const counts = new Map<number, number>()
  for (const point of failures.hourly) {
    const bucket = bucketOf(point.ts)
    counts.set(bucket, (counts.get(bucket) ?? 0) + point.count)
  }
  const bars: { ts: number; count: number; daily: boolean }[] = []
  for (
    let ts = bucketOf(query.startTimestamp);
    ts <= query.endTimestamp;
    ts += step
  ) {
    bars.push({ ts, count: counts.get(ts) ?? 0, daily })
  }
  return bars
}

function FailureTableRow(props: {
  row: FailureRow
  index: number
  dim: FailureDim
  maxCount: number
  query: DashboardQuery
  showUsers: boolean
}) {
  const { t } = useTranslation()
  const { row } = props
  const [open, setOpen] = useState(false)
  const variants = row.variants ?? []
  const search: Record<string, unknown> = {
    type: [String(row.log_type)],
    startTime: props.query.startTimestamp * 1000,
    endTime: props.query.endTimestamp * 1000,
  }
  if (props.dim === 'model') search.model = row.key
  if (props.dim === 'reason' && row.top_model) search.model = row.top_model
  if (props.dim === 'token') search.token = row.key
  if (props.dim === 'user') search.username = row.name
  if (props.dim === 'channel') search.channel = row.key

  return (
    <>
      <tr className={cn('border-b', props.index === 0 && 'bg-orange-50/40')}>
        <td className='px-2 py-2 font-mono tabular-nums'>{props.index + 1}</td>
        <td className='max-w-[420px] px-2 py-2'>
          {props.dim === 'reason' ? (
            <div className='flex flex-col gap-0.5'>
              <span className='font-semibold'>
                {reasonTitle(t, row.category, row.status)}
              </span>
              {row.sample && (
                <span className='text-muted-foreground font-mono text-[11.5px] break-words'>
                  {row.sample}
                </span>
              )}
              {variants.length > 1 && (
                <button
                  type='button'
                  aria-expanded={open}
                  onClick={() => setOpen((value) => !value)}
                  className='cursor-pointer self-start text-[11.5px] text-blue-700 hover:underline dark:text-blue-400'
                >
                  {open
                    ? t('Hide messages')
                    : t('{{count}} different messages', {
                        count: variants.length,
                      })}
                </button>
              )}
            </div>
          ) : (
            <span className='font-mono'>{row.name || '—'}</span>
          )}
        </td>
        <td className='px-2 py-2 font-mono font-semibold tabular-nums'>
          {formatNumber(row.count)}
        </td>
        <td className='px-2 py-2'>
          <div className='bg-muted h-1.5 rounded-full'>
            <div
              className='h-1.5 rounded-full bg-orange-500'
              style={{
                width: `${props.maxCount > 0 ? (row.count / props.maxCount) * 100 : 0}%`,
              }}
            />
          </div>
        </td>
        <td className='px-2 py-2 font-mono tabular-nums'>
          {row.refund_quota > 0 ? formatBillAmount(row.refund_quota) : '—'}
        </td>
        <td className='max-w-[220px] truncate px-2 py-2 text-xs'>
          {props.dim === 'reason' ? (
            <span className='font-mono'>{row.top_model || '—'}</span>
          ) : (
            reasonTitle(t, row.top_category, row.top_status)
          )}
        </td>
        {props.showUsers && (
          <td className='px-2 py-2 font-mono tabular-nums'>
            {formatNumber(row.users ?? 0)}
          </td>
        )}
        <td className='px-2 py-2 font-mono text-xs whitespace-nowrap tabular-nums'>
          {localDateTime(row.last_at)}
        </td>
        <td className='px-2 py-2 text-xs whitespace-nowrap'>
          <Link
            to='/usage-logs/$section'
            params={{ section: 'common' }}
            search={search}
            className='text-blue-700 hover:underline dark:text-blue-400'
          >
            {t('View logs →')}
          </Link>
        </td>
      </tr>
      {open && (
        <tr className='bg-muted/30 border-b'>
          <td />
          <td colSpan={props.showUsers ? 8 : 7} className='px-2 py-2'>
            <ul className='flex flex-col gap-1'>
              {variants.map((variant) => (
                <li key={variant.key} className='flex gap-3 text-[11.5px]'>
                  <span className='w-12 shrink-0 text-right font-mono tabular-nums'>
                    {formatNumber(variant.count)}
                  </span>
                  <span className='text-muted-foreground font-mono break-words'>
                    {variant.key}
                  </span>
                </li>
              ))}
            </ul>
          </td>
        </tr>
      )}
    </>
  )
}

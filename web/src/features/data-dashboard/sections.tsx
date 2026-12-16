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
import { ChevronDown, ChevronRight } from 'lucide-react'
import { Fragment, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { formatBillAmount } from '@/features/wallet/lib/bill'
import { formatCompactNumber, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  buildTrend,
  cacheHitRate,
  changeRatio,
  formatPercent,
  KIND_COLORS,
  MODEL_KINDS,
  rangeMinutes,
  type TrendBucket,
} from './lib'
import type {
  DashboardData,
  DashboardQuery,
  DashboardShare,
  FailureData,
  Granularity,
  ModelKind,
  TrendMetric,
} from './types'
import { Panel, Segmented, Stat } from './ui'

const KIND_LABELS: Record<ModelKind, string> = {
  text: 'Text',
  image: 'Image',
  video: 'Video',
}

/**
 * The figures at the top. A user's own view starts with the balance; the
 * whole site, or another user, starts with spending and ends with failures.
 */
export function KpiCards(props: {
  data: DashboardData
  query: DashboardQuery
  balance?: { quota: number; usedQuota: number; daysLeft: number | null }
  failures?: FailureData
  onOpenFailures?: () => void
  rangeLabel: string
}) {
  const { t } = useTranslation()
  const { totals, previous } = props.data
  const minutes = rangeMinutes(props.query)
  const tokens =
    totals.prompt_tokens +
    totals.completion_tokens +
    totals.cache_read_tokens +
    totals.cache_creation_tokens
  const previousTokens =
    previous.prompt_tokens +
    previous.completion_tokens +
    previous.cache_read_tokens +
    previous.cache_creation_tokens
  const ownView = props.balance !== undefined
  const compare = (current: number, before: number) =>
    ownView ? undefined : changeRatio(current, before)
  const kindNote = MODEL_KINDS.map(
    (kind) =>
      `${t(KIND_LABELS[kind])} ${formatBillAmount(totals.kind_quota[kind] ?? 0)}`
  ).join(' · ')
  const spendingLabel = t('Spending ({{range}})', { range: props.rangeLabel })
  const spendingChange = changeRatio(totals.quota, previous.quota)

  return (
    <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-[1.25fr_repeat(4,minmax(0,1fr))]'>
      {ownView ? (
        <>
          <BalanceCard balance={props.balance} />
          <Stat
            label={spendingLabel}
            value={formatBillAmount(totals.quota)}
            note={kindNote}
          />
        </>
      ) : (
        <div className='flex min-w-0 flex-col gap-1.5 rounded-xl border border-slate-900 bg-slate-900 p-4 text-white dark:border-slate-700 dark:bg-slate-800'>
          <span className='text-[12.5px] text-slate-300'>{spendingLabel}</span>
          <span className='truncate font-mono text-[22px] font-semibold tabular-nums'>
            {formatBillAmount(totals.quota)}
          </span>
          <span className='text-xs text-slate-300'>{kindNote}</span>
          {spendingChange != null && (
            <span
              className={cn(
                'text-xs',
                spendingChange >= 0 ? 'text-green-300' : 'text-red-300'
              )}
            >
              {t('{{change}} on the previous period', {
                change: `${spendingChange > 0 ? '+' : ''}${(spendingChange * 100).toFixed(1)}%`,
              })}
            </span>
          )}
        </div>
      )}
      <Stat
        label={t('Requests')}
        value={formatNumber(totals.count)}
        note={t('Average RPM {{value}}', {
          value: (totals.count / minutes).toFixed(1),
        })}
        change={compare(totals.count, previous.count)}
      />
      <Stat
        label={t('Tokens')}
        value={formatCompactNumber(tokens)}
        note={t('Input {{input}} · Output {{output}} · Cache {{cache}}', {
          input: formatCompactNumber(totals.prompt_tokens),
          output: formatCompactNumber(totals.completion_tokens),
          cache: formatCompactNumber(
            totals.cache_read_tokens + totals.cache_creation_tokens
          ),
        })}
        change={compare(tokens, previousTokens)}
      />
      <Stat
        label={t('Average TPM')}
        value={formatNumber(Math.round(tokens / minutes))}
        note={t('Cache hit {{rate}}', {
          rate: formatPercent(cacheHitRate(totals)),
        })}
        change={compare(tokens, previousTokens)}
      />
      {!ownView && (
        <button
          type='button'
          onClick={props.onOpenFailures}
          className='bg-card hover:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1.5 rounded-xl border p-4 text-left'
        >
          <span className='text-muted-foreground text-[12.5px]'>
            {t('Failures and refunds')}
          </span>
          <span className='truncate font-mono text-[22px] font-semibold tabular-nums'>
            {props.failures && totals.count > 0
              ? formatPercent(props.failures.failures / totals.count)
              : '—'}
          </span>
          <span className='text-muted-foreground text-xs'>
            {props.failures
              ? t('{{count}} failed · refunded {{amount}}', {
                  count: formatNumber(props.failures.failures),
                  amount: formatBillAmount(props.failures.refund_quota),
                })
              : t('Loading…')}
          </span>
          <span className='text-xs text-blue-700 dark:text-blue-400'>
            {t('See the details below ↓')}
          </span>
        </button>
      )}
    </div>
  )
}

function BalanceCard(props: {
  balance?: { quota: number; usedQuota: number; daysLeft: number | null }
}) {
  const { t } = useTranslation()
  const balance = props.balance
  const daysLeft = balance?.daysLeft
  return (
    <div className='flex min-w-0 flex-col gap-1.5 rounded-xl border border-slate-900 bg-slate-900 p-4 text-white dark:border-slate-700 dark:bg-slate-800'>
      <span className='text-[12.5px] text-slate-300'>{t('Balance')}</span>
      <span className='truncate font-mono text-[22px] font-semibold tabular-nums'>
        {formatBillAmount(balance?.quota ?? 0)}
      </span>
      <span className='text-xs text-slate-300'>
        {t('Spent in total {{amount}}', {
          amount: formatBillAmount(balance?.usedQuota ?? 0),
        })}
      </span>
      {daysLeft != null && (
        <span
          className={cn(
            'text-xs',
            daysLeft <= 7 ? 'text-amber-300' : 'text-slate-300'
          )}
        >
          {daysLeft < 1
            ? t('At the last 7 days of use, lasts less than a day')
            : t('At the last 7 days of use, lasts about {{days}} days', {
                days: daysLeft,
              })}
        </span>
      )}
      <Button
        size='sm'
        variant='secondary'
        className='mt-1 h-7 self-start bg-white px-3 text-slate-900 hover:bg-slate-100'
        render={<Link to='/wallet' />}
      >
        {t('Top up')}
      </Button>
    </div>
  )
}

export function TrendPanel(props: {
  data: DashboardData
  query: DashboardQuery
  granularity: Granularity
  onGranularityChange: (value: Granularity) => void
  onPickDate: (date: string) => void
}) {
  const { t } = useTranslation()
  const [metric, setMetric] = useState<TrendMetric>('quota')
  const buckets = useMemo(
    () => buildTrend(props.data.points, props.query, props.granularity, metric),
    [props.data.points, props.query, props.granularity, metric]
  )
  const max = Math.max(...buckets.map((bucket) => bucket.total), 0)
  const format = (value: number) =>
    metric === 'quota' ? formatBillAmount(value) : formatCompactNumber(value)

  // Average and peak per local day, whatever the granularity.
  const daily = useMemo(
    () =>
      props.granularity === 'day'
        ? buckets
        : buildTrend(props.data.points, props.query, 'day', metric),
    [buckets, props.granularity, props.data.points, props.query, metric]
  )
  const peak = daily.reduce<TrendBucket | null>(
    (best, bucket) => (!best || bucket.total > best.total ? bucket : best),
    null
  )
  const average =
    daily.length > 0
      ? daily.reduce((sum, bucket) => sum + bucket.total, 0) / daily.length
      : 0
  const kindTotals = MODEL_KINDS.map((kind) => ({
    kind,
    value: buckets.reduce((sum, bucket) => sum + bucket.values[kind], 0),
  }))
  const grandTotal = kindTotals.reduce((sum, item) => sum + item.value, 0)
  const labelEvery = Math.max(1, Math.ceil(buckets.length / 8))

  return (
    <Panel
      title={t('Daily trend')}
      aside={
        peak && peak.total > 0
          ? t('Daily average {{avg}} · Peak {{date}} {{peak}}', {
              avg: format(average),
              date: peak.label,
              peak: format(peak.total),
            })
          : undefined
      }
      actions={
        <>
          <Segmented
            label={t('Metric')}
            value={metric}
            onChange={setMetric}
            options={[
              { value: 'quota', label: t('Cost') },
              { value: 'count', label: t('Requests') },
              { value: 'tokens', label: t('Tokens') },
            ]}
          />
          <Segmented
            label={t('Granularity')}
            value={props.granularity}
            onChange={props.onGranularityChange}
            options={[
              { value: 'hour', label: t('Hourly') },
              { value: 'day', label: t('Daily') },
              { value: 'week', label: t('Weekly') },
            ]}
          />
        </>
      }
    >
      <div
        className='flex min-h-[210px] flex-1 items-end gap-[3px] border-b pt-2'
        role='img'
        aria-label={t('Daily trend')}
      >
        {buckets.map((bucket) => (
          <button
            key={bucket.key}
            type='button'
            title={`${bucket.label}  ${format(bucket.total)}`}
            onClick={() => props.onPickDate(bucket.date)}
            className='group flex h-full min-w-0 flex-1 cursor-pointer flex-col justify-end'
          >
            <div
              className='flex w-full flex-col overflow-hidden rounded-t-[3px] group-hover:opacity-80'
              style={{ height: max > 0 ? `${(bucket.total / max) * 100}%` : 0 }}
            >
              {(['video', 'image', 'text'] as ModelKind[]).map((kind) =>
                bucket.values[kind] > 0 ? (
                  <div
                    key={kind}
                    style={{
                      flexGrow: bucket.values[kind],
                      background: KIND_COLORS[kind],
                    }}
                  />
                ) : null
              )}
            </div>
          </button>
        ))}
      </div>
      <div className='text-muted-foreground flex gap-[3px] text-[11px]'>
        {buckets.map((bucket, index) => (
          <span
            key={bucket.key}
            className='min-w-0 flex-1 overflow-visible text-center whitespace-nowrap'
          >
            {index % labelEvery === 0 ? bucket.label : ''}
          </span>
        ))}
      </div>
      <div className='text-muted-foreground flex flex-wrap gap-4 text-xs'>
        {kindTotals.map(({ kind, value }) => (
          <span key={kind} className='inline-flex items-center gap-1.5'>
            <span
              className='inline-block size-2.5 rounded-[2px]'
              style={{ background: KIND_COLORS[kind] }}
            />
            {t(KIND_LABELS[kind])}
            {grandTotal > 0 && ` ${formatPercent(value / grandTotal, 0)}`}
          </span>
        ))}
      </div>
    </Panel>
  )
}

export function BreakdownPanel(props: {
  data: DashboardData
  siteWide: boolean
}) {
  const { t } = useTranslation()
  const tabs = props.siteWide
    ? (['model', 'user', 'channel', 'group'] as const)
    : (['model', 'token', 'group'] as const)
  const [tab, setTab] = useState<string>('model')
  const labels: Record<string, string> = {
    model: t('Model'),
    user: t('User'),
    channel: t('Channel'),
    group: t('Group'),
    token: t('API Key'),
  }
  const shares: DashboardShare[] = props.data.breakdowns[tab] ?? []
  const max = Math.max(
    ...shares.filter((s) => !s.others).map((s) => s.quota),
    1
  )

  return (
    <Panel
      title={t('Cost breakdown')}
      actions={
        <Segmented
          label={t('Breakdown')}
          value={tab}
          onChange={setTab}
          options={tabs.map((value) => ({ value, label: labels[value] }))}
        />
      }
    >
      {shares.length === 0 && (
        <p className='text-muted-foreground py-6 text-center text-sm'>
          {t('No usage in this period')}
        </p>
      )}
      {shares.map((share) => (
        <div key={share.key} className='flex min-w-0 flex-col gap-1'>
          <div className='flex justify-between gap-3 text-[13px]'>
            <span className='truncate font-mono'>
              {share.others
                ? t('{{count}} others', { count: share.others })
                : share.name || share.key || t('Default')}
            </span>
            <span className='shrink-0 font-mono tabular-nums'>
              {formatBillAmount(share.quota)}
            </span>
          </div>
          <div className='bg-muted h-1.5 rounded-full'>
            <div
              className={cn(
                'h-1.5 rounded-full',
                share.others ? 'bg-slate-400' : 'bg-blue-500'
              )}
              style={{ width: `${Math.min(100, (share.quota / max) * 100)}%` }}
            />
          </div>
        </div>
      ))}
    </Panel>
  )
}

const DAYS_PER_PAGE = 10

export function DayTable(props: {
  data: DashboardData
  siteWide: boolean
  highlightDate?: string
}) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)
  const [open, setOpen] = useState<string | null>(null)
  const days = props.data.days
  const pages = Math.max(1, Math.ceil(days.length / DAYS_PER_PAGE))
  // Clicking a bar of the trend opens the page of that day.
  useEffect(() => {
    if (!props.highlightDate) return
    const index = days.findIndex((day) => day.date === props.highlightDate)
    if (index >= 0) setPage(Math.floor(index / DAYS_PER_PAGE))
  }, [props.highlightDate, days])
  const currentPage = Math.min(page, pages - 1)
  const shown = days.slice(
    currentPage * DAYS_PER_PAGE,
    (currentPage + 1) * DAYS_PER_PAGE
  )
  const sum = (
    models: (typeof days)[number]['models'],
    pick: (m: (typeof days)[number]['models'][number]) => number
  ) => models.reduce((total, m) => total + pick(m), 0)

  return (
    <Panel
      title={t('Daily details')}
      aside={t('Click a day to see each model')}
      actions={
        pages > 1 && (
          <div className='flex items-center gap-2 text-xs'>
            <Button
              size='sm'
              variant='outline'
              disabled={currentPage === 0}
              onClick={() => setPage(currentPage - 1)}
            >
              {t('Previous')}
            </Button>
            <span className='text-muted-foreground tabular-nums'>
              {currentPage + 1} / {pages}
            </span>
            <Button
              size='sm'
              variant='outline'
              disabled={currentPage >= pages - 1}
              onClick={() => setPage(currentPage + 1)}
            >
              {t('Next')}
            </Button>
          </div>
        )
      }
    >
      <div className='overflow-x-auto'>
        <table className='w-full min-w-[640px] border-collapse text-[13px]'>
          <thead>
            <tr className='text-muted-foreground border-b text-left text-xs'>
              <th className='px-2 py-2 font-semibold'>{t('Date')}</th>
              <th className='px-2 py-2 font-semibold'>{t('Requests')}</th>
              {props.siteWide && (
                <th className='px-2 py-2 font-semibold'>{t('Active users')}</th>
              )}
              <th className='px-2 py-2 font-semibold'>{t('Input Tokens')}</th>
              <th className='px-2 py-2 font-semibold'>{t('Output Tokens')}</th>
              <th className='px-2 py-2 font-semibold'>{t('Cache')}</th>
              <th className='px-2 py-2 font-semibold'>{t('Refunds')}</th>
              <th className='px-2 py-2 text-right font-semibold'>
                {t('Cost')}
              </th>
            </tr>
          </thead>
          <tbody className='font-mono tabular-nums'>
            {shown.length === 0 && (
              <tr>
                <td
                  colSpan={8}
                  className='text-muted-foreground py-6 text-center font-sans'
                >
                  {t('No usage in this period')}
                </td>
              </tr>
            )}
            {shown.map((day) => {
              const expanded = open === day.date
              return (
                <Fragment key={day.date}>
                  <tr
                    id={`dashboard-day-${day.date}`}
                    className={cn(
                      'hover:bg-muted/60 cursor-pointer border-b',
                      day.date === props.highlightDate &&
                        'bg-blue-50 dark:bg-blue-950/40'
                    )}
                    onClick={() => setOpen(expanded ? null : day.date)}
                  >
                    <td className='px-2 py-2'>
                      <span className='inline-flex items-center gap-1'>
                        {expanded ? (
                          <ChevronDown className='size-3.5' />
                        ) : (
                          <ChevronRight className='size-3.5' />
                        )}
                        {day.date}
                      </span>
                    </td>
                    <td className='px-2 py-2'>
                      {formatNumber(sum(day.models, (m) => m.count))}
                    </td>
                    {props.siteWide && (
                      <td className='px-2 py-2'>
                        {formatNumber(day.active_users ?? 0)}
                      </td>
                    )}
                    <td className='px-2 py-2'>
                      {formatCompactNumber(
                        sum(day.models, (m) => m.prompt_tokens)
                      )}
                    </td>
                    <td className='px-2 py-2'>
                      {formatCompactNumber(
                        sum(day.models, (m) => m.completion_tokens)
                      )}
                    </td>
                    <td className='px-2 py-2'>
                      {formatCompactNumber(
                        sum(
                          day.models,
                          (m) => m.cache_read_tokens + m.cache_creation_tokens
                        )
                      )}
                    </td>
                    <td className='px-2 py-2'>
                      {formatBillAmount(sum(day.models, (m) => m.refund_quota))}
                    </td>
                    <td className='px-2 py-2 text-right font-semibold'>
                      {formatBillAmount(sum(day.models, (m) => m.quota))}
                    </td>
                  </tr>
                  {expanded &&
                    day.models.map((m) => (
                      <tr
                        key={m.model_name}
                        className='bg-muted/30 text-muted-foreground border-b text-xs'
                      >
                        <td className='truncate px-2 py-1.5 ps-7'>
                          {m.model_name}
                        </td>
                        <td className='px-2 py-1.5'>{formatNumber(m.count)}</td>
                        {props.siteWide && <td />}
                        <td className='px-2 py-1.5'>
                          {formatCompactNumber(m.prompt_tokens)}
                        </td>
                        <td className='px-2 py-1.5'>
                          {formatCompactNumber(m.completion_tokens)}
                        </td>
                        <td className='px-2 py-1.5'>
                          {formatCompactNumber(
                            m.cache_read_tokens + m.cache_creation_tokens
                          )}
                        </td>
                        <td className='px-2 py-1.5'>
                          {formatBillAmount(m.refund_quota)}
                        </td>
                        <td className='px-2 py-1.5 text-right'>
                          {formatBillAmount(m.quota)}
                        </td>
                      </tr>
                    ))}
                </Fragment>
              )
            })}
          </tbody>
        </table>
      </div>
    </Panel>
  )
}

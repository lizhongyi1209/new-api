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
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getUserPerf } from './api'
import { formatDuration, formatPercent, localDate, successTone } from './lib'
import type { DashboardQuery, PerfCategory } from './types'
import { Panel, Segmented } from './ui'

const FAILURE_LABELS: Record<string, string> = {
  timeout: 'Upstream timed out',
  rate_limited: 'Upstream rate limited',
  upstream_error: 'Upstream error',
  stream_interrupted: 'Response interrupted',
  unavailable: 'No route available',
  task_failed: 'Task failed',
  other: 'Other error',
}

/**
 * Success rate, latency and throughput of one user's calls (the signed-in
 * user unless an administrator picks someone; 0 = whole site).
 */
export function PerfPanel(props: {
  query: DashboardQuery
  userId?: number
  userPicker?: React.ReactNode
}) {
  const { t } = useTranslation()
  const [category, setCategory] = useState<PerfCategory>('all')
  const { data, isLoading } = useQuery({
    queryKey: ['data-dashboard', 'perf', props.query, category, props.userId],
    queryFn: () => getUserPerf(props.query, category, props.userId),
  })
  const totals = data?.totals
  const empty = !isLoading && (!totals || totals.requests === 0)

  return (
    <Panel
      title={t('Call performance')}
      aside={
        props.userId === undefined
          ? t('Only your own calls, for the period above')
          : undefined
      }
      actions={
        <>
          {props.userPicker}
          <Segmented
            label={t('Category')}
            value={category}
            onChange={setCategory}
            options={[
              { value: 'all', label: t('All') },
              { value: 'text', label: t('Text') },
              { value: 'image', label: t('Image') },
              { value: 'video', label: t('Video') },
            ]}
          />
        </>
      }
    >
      {empty ? (
        <p className='text-muted-foreground py-6 text-center text-sm'>
          {data?.since
            ? t('No calls in this period. Statistics start on {{date}}.', {
                date: localDate(data.since),
              })
            : t('Statistics start with your next call.')}
        </p>
      ) : (
        <>
          <div className='grid grid-cols-2 gap-2.5 lg:grid-cols-4'>
            <Figure
              label={t('Success rate')}
              value={totals ? formatPercent(totals.success_rate) : '—'}
              valueClass={totals ? successTone(totals.success_rate) : ''}
              note={t('{{count}} failed', { count: totals?.failures ?? 0 })}
            />
            <Figure
              label={t('Average latency')}
              value={formatDuration(totals?.avg_latency_ms ?? 0)}
              note={`P90 ${formatDuration(totals?.p90_latency_ms ?? 0)}`}
            />
            <Figure
              label={t('First token (streaming)')}
              value={formatDuration(totals?.avg_ttft_ms ?? 0)}
              note={
                totals?.ttft_count
                  ? `P90 ${formatDuration(totals.p90_ttft_ms)}`
                  : t('No streaming calls')
              }
            />
            <Figure
              label={t('Throughput')}
              value={
                totals?.throughput
                  ? `${Math.round(totals.throughput)} t/s`
                  : '—'
              }
              note={t('Output tokens per second')}
            />
          </div>
          <div className='grid gap-4 lg:grid-cols-[minmax(0,1.8fr)_minmax(0,1fr)]'>
            <div className='overflow-x-auto'>
              <table className='w-full min-w-[520px] border-collapse text-[13px]'>
                <thead>
                  <tr className='text-muted-foreground border-b text-left text-xs'>
                    <th className='px-2 py-2 font-semibold'>{t('Model')}</th>
                    <th className='px-2 py-2 font-semibold'>{t('Requests')}</th>
                    <th className='px-2 py-2 font-semibold'>
                      {t('Success rate')}
                    </th>
                    <th className='px-2 py-2 font-semibold'>
                      {t('Average latency')}
                    </th>
                    <th className='px-2 py-2 font-semibold'>
                      {t('First token')}
                    </th>
                    <th className='px-2 py-2 font-semibold'>
                      {t('Throughput')}
                    </th>
                  </tr>
                </thead>
                <tbody className='font-mono tabular-nums'>
                  {(data?.models ?? []).slice(0, 10).map((row) => (
                    <tr key={row.model_name} className='border-b'>
                      <td className='max-w-[220px] truncate px-2 py-2'>
                        {row.model_name}
                      </td>
                      <td className='px-2 py-2'>
                        {formatNumber(row.requests)}
                      </td>
                      <td
                        className={cn(
                          'px-2 py-2 font-semibold',
                          successTone(row.success_rate)
                        )}
                      >
                        {formatPercent(row.success_rate)}
                      </td>
                      <td className='px-2 py-2'>
                        {formatDuration(row.avg_latency_ms)}
                      </td>
                      <td className='px-2 py-2'>
                        {formatDuration(row.avg_ttft_ms)}
                      </td>
                      <td className='px-2 py-2'>
                        {row.throughput
                          ? `${Math.round(row.throughput)} t/s`
                          : '—'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className='flex flex-col gap-2'>
              <span className='text-muted-foreground text-[12.5px]'>
                {t('Top failure reasons')}
              </span>
              {(data?.failures ?? []).length === 0 && (
                <span className='text-muted-foreground text-sm'>
                  {t('No failures')}
                </span>
              )}
              {(data?.failures ?? []).slice(0, 3).map((failure) => (
                <Link
                  key={failure.reason}
                  to='/usage-logs/$section'
                  params={{ section: 'common' }}
                  search={{ type: ['5'] }}
                  className='hover:bg-muted flex justify-between gap-2 rounded-lg border px-2.5 py-2 text-[13px]'
                >
                  <span>
                    {t(FAILURE_LABELS[failure.reason] ?? FAILURE_LABELS.other)}
                  </span>
                  <span className='font-mono tabular-nums'>
                    {formatNumber(failure.count)}
                  </span>
                </Link>
              ))}
              {(data?.failures ?? []).length > 0 && (
                <span className='text-muted-foreground text-xs'>
                  {t('Click to open the failed calls in the usage logs')}
                </span>
              )}
            </div>
          </div>
        </>
      )}
    </Panel>
  )
}

function Figure(props: {
  label: string
  value: string
  note?: string
  valueClass?: string
}) {
  return (
    <div className='bg-muted/50 flex flex-col gap-0.5 rounded-lg px-3 py-2.5'>
      <span className='text-muted-foreground text-[12.5px]'>{props.label}</span>
      <span
        className={cn(
          'font-mono text-lg font-semibold tabular-nums',
          props.valueClass
        )}
      >
        {props.value}
      </span>
      {props.note && (
        <span className='text-muted-foreground text-xs'>{props.note}</span>
      )}
    </div>
  )
}

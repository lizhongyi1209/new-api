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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getUserPerf } from './api'
import {
  formatDuration,
  formatPercent,
  localDate,
  localDateTime,
  successTone,
} from './lib'
import type { DashboardQuery, PerfCategory } from './types'
import { Figure, Panel, Segmented } from './ui'

/**
 * Success rate, latency and throughput of calls: the signed-in user's, or for
 * administrators the whole site's (userId 0) or one user's.
 */
export function PerfPanel(props: { query: DashboardQuery; userId?: number }) {
  const { t } = useTranslation()
  const [category, setCategory] = useState<PerfCategory>('all')
  const { data, isLoading } = useQuery({
    queryKey: ['data-dashboard', 'perf', props.query, category, props.userId],
    queryFn: () => getUserPerf(props.query, category, props.userId),
  })
  const totals = data?.totals
  const empty = !isLoading && (!totals || totals.requests === 0)
  let scopeNote = t('Calls of this user, for the period above')
  if (props.userId === 0) scopeNote = t('Calls of every user on the site')
  if (props.userId === undefined) {
    scopeNote = t('Only your own calls, for the period above')
  }

  return (
    <Panel
      title={t('Call performance')}
      aside={
        data?.since
          ? `${scopeNote} · ${t('Counted since {{date}}', { date: localDateTime(data.since) })}`
          : scopeNote
      }
      actions={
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
              note={t('{{count}} failed · details below', {
                count: totals?.failures ?? 0,
              })}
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
          <div className='overflow-x-auto'>
            <table className='w-full min-w-[620px] border-collapse text-[13px]'>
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
                  <th className='px-2 py-2 font-semibold'>P90</th>
                  <th className='px-2 py-2 font-semibold'>
                    {t('First token')}
                  </th>
                  <th className='px-2 py-2 font-semibold'>{t('Throughput')}</th>
                </tr>
              </thead>
              <tbody className='font-mono tabular-nums'>
                {(data?.models ?? []).slice(0, 10).map((row) => (
                  <tr key={row.model_name} className='border-b'>
                    <td className='max-w-[260px] truncate px-2 py-2'>
                      {row.model_name}
                    </td>
                    <td className='px-2 py-2'>{formatNumber(row.requests)}</td>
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
                      {formatDuration(row.p90_latency_ms)}
                    </td>
                    <td className='px-2 py-2'>
                      {row.ttft_count ? formatDuration(row.avg_ttft_ms) : '—'}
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
        </>
      )}
    </Panel>
  )
}

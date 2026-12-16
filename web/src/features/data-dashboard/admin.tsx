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
import { useTranslation } from 'react-i18next'

import { formatBillAmount } from '@/features/wallet/lib/bill'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getChannelPerf } from './api'
import { formatDuration, formatPercent, successTone } from './lib'
import type { DashboardData, DashboardQuery, DashboardShare } from './types'
import { Panel } from './ui'

const CHANNEL_ROWS = 8
const FLOW_ITEMS = 4

/** Success rate and latency per channel, busiest first. */
export function ChannelHealthPanel(props: { query: DashboardQuery }) {
  const { t } = useTranslation()
  const { data = [], isLoading } = useQuery({
    queryKey: ['data-dashboard', 'channel-perf', props.query],
    queryFn: () => getChannelPerf(props.query),
  })
  return (
    <Panel
      title={t('Performance health · Channels')}
      aside={t('By request count · {{count}} channels', { count: data.length })}
    >
      {!isLoading && data.length === 0 ? (
        <p className='text-muted-foreground py-6 text-center text-sm'>
          {t('Statistics start with the next call.')}
        </p>
      ) : (
        <div className='overflow-x-auto'>
          <table className='w-full min-w-[420px] border-collapse text-[12.5px]'>
            <thead>
              <tr className='text-muted-foreground border-b text-left text-xs'>
                <th className='px-2 py-1.5 font-semibold'>{t('Channel')}</th>
                <th className='px-2 py-1.5 font-semibold'>{t('Requests')}</th>
                <th className='px-2 py-1.5 font-semibold'>
                  {t('Success rate')}
                </th>
                <th className='px-2 py-1.5 font-semibold'>
                  {t('Average latency')}
                </th>
                <th className='px-2 py-1.5 font-semibold'>
                  {t('First token')}
                </th>
              </tr>
            </thead>
            <tbody className='font-mono tabular-nums'>
              {data.slice(0, CHANNEL_ROWS).map((row) => (
                <tr key={row.channel_id} className='border-b'>
                  <td className='max-w-[180px] truncate px-2 py-1.5'>
                    #{row.channel_id} {row.name}
                  </td>
                  <td className='px-2 py-1.5'>{formatNumber(row.requests)}</td>
                  <td
                    className={cn(
                      'px-2 py-1.5 font-semibold',
                      successTone(row.success_rate)
                    )}
                  >
                    {formatPercent(row.success_rate)}
                  </td>
                  <td className='px-2 py-1.5'>
                    {formatDuration(row.avg_latency_ms)}
                  </td>
                  <td className='px-2 py-1.5'>
                    {formatDuration(row.avg_ttft_ms)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  )
}

/** The biggest spenders of the period. */
export function UserRankPanel(props: { data: DashboardData }) {
  const { t } = useTranslation()
  const ranks = props.data.user_rank ?? []
  return (
    <Panel
      title={t('Top users')}
      aside={t('Active users {{active}} · New {{new}}', {
        active: formatNumber(props.data.active_users ?? 0),
        new: formatNumber(props.data.new_users ?? 0),
      })}
    >
      <div className='overflow-x-auto'>
        <table className='w-full min-w-[420px] border-collapse text-[12.5px]'>
          <thead>
            <tr className='text-muted-foreground border-b text-left text-xs'>
              <th className='px-2 py-1.5 font-semibold'>#</th>
              <th className='px-2 py-1.5 font-semibold'>{t('User')}</th>
              <th className='px-2 py-1.5 font-semibold'>{t('Requests')}</th>
              <th className='px-2 py-1.5 font-semibold'>{t('Main model')}</th>
              <th className='px-2 py-1.5 text-right font-semibold'>
                {t('Spending')}
              </th>
            </tr>
          </thead>
          <tbody className='font-mono tabular-nums'>
            {ranks.map((rank, index) => (
              <tr key={rank.user_id} className='border-b'>
                <td className='px-2 py-1.5'>{index + 1}</td>
                <td className='max-w-[140px] truncate px-2 py-1.5'>
                  {rank.username || `#${rank.user_id}`}
                </td>
                <td className='px-2 py-1.5'>{formatNumber(rank.count)}</td>
                <td className='max-w-[160px] truncate px-2 py-1.5 font-sans'>
                  {rank.top_model}
                </td>
                <td className='px-2 py-1.5 text-right font-semibold'>
                  {formatBillAmount(rank.quota)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Panel>
  )
}

const FLOW_COLORS = [
  [
    'bg-blue-100 dark:bg-blue-950',
    'bg-indigo-100 dark:bg-indigo-950',
    'bg-pink-100 dark:bg-pink-950',
    'bg-amber-100 dark:bg-amber-950',
  ],
  [
    'bg-blue-200 dark:bg-blue-900',
    'bg-indigo-200 dark:bg-indigo-900',
    'bg-violet-200 dark:bg-violet-900',
    'bg-amber-200 dark:bg-amber-900',
  ],
  [
    'bg-blue-300 dark:bg-blue-800',
    'bg-violet-300 dark:bg-violet-800',
    'bg-pink-300 dark:bg-pink-800',
    'bg-amber-300 dark:bg-amber-800',
  ],
]

/** Where the spending goes: group, channel and model, top four of each. */
export function FlowPanel(props: { data: DashboardData }) {
  const { t } = useTranslation()
  const total = Math.max(props.data.totals.quota, 1)
  const columns: { title: string; shares: DashboardShare[]; noun: string }[] = [
    {
      title: t('Group'),
      shares: props.data.breakdowns.group ?? [],
      noun: t('groups'),
    },
    {
      title: t('Channel'),
      shares: props.data.breakdowns.channel ?? [],
      noun: t('channels'),
    },
    {
      title: t('Model'),
      shares: props.data.breakdowns.model ?? [],
      noun: t('models'),
    },
  ]
  return (
    <Panel
      title={t('Traffic flow')}
      aside={t('Group → Channel → Model, by cost')}
    >
      <div className='grid grid-cols-1 gap-4 sm:grid-cols-3 sm:gap-7'>
        {columns.map((column, columnIndex) => {
          const top = column.shares
            .filter((s) => !s.others)
            .slice(0, FLOW_ITEMS)
          const rest = column.shares.filter((s) => !top.includes(s))
          const items = top.map((share) => ({
            key: share.key,
            label: share.name || share.key || t('Default'),
            quota: share.quota,
          }))
          if (rest.length > 0) {
            const others = rest.reduce((sum, s) => sum + (s.others ?? 1), 0)
            items.push({
              key: '__rest__',
              label: t('{{count}} other {{noun}}', {
                count: others,
                noun: column.noun,
              }),
              quota: rest.reduce((sum, s) => sum + s.quota, 0),
            })
          }
          return (
            <div key={column.title} className='flex h-[200px] flex-col gap-1'>
              <span className='text-muted-foreground text-xs'>
                {column.title}
              </span>
              {items.map((item, index) => (
                <div
                  key={item.key}
                  className={cn(
                    'flex min-h-[22px] items-center justify-between gap-2 overflow-hidden rounded-md px-2 text-[11.5px]',
                    item.key === '__rest__'
                      ? 'bg-muted'
                      : FLOW_COLORS[columnIndex][index % 4]
                  )}
                  style={{ flexGrow: Math.max(item.quota, 0) / total }}
                >
                  <span className='truncate'>{item.label}</span>
                  <span className='shrink-0 font-mono'>
                    {formatPercent(Math.max(item.quota, 0) / total, 0)}
                  </span>
                </div>
              ))}
            </div>
          )
        })}
      </div>
    </Panel>
  )
}

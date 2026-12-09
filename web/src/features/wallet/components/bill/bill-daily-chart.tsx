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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { formatBillAmount, type BillDayTotal } from '../../lib/bill'

interface BillDailyChartProps {
  days: BillDayTotal[]
  selectedDate: string | null
  onSelectDate: (date: string) => void
}

const CHART_HEIGHT = 200

function shortDate(date: string): string {
  const [, month, day] = date.split('-')
  return `${Number(month)}/${Number(day)}`
}

/** Daily net spending; exact amounts show on hover. */
export function BillDailyChart(props: BillDailyChartProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [hovered, setHovered] = useState<number | null>(null)
  const max = Math.max(...props.days.map((day) => day.quota), 0)
  const peak = props.days.find((day) => day.quota === max && max > 0)
  const average =
    props.days.reduce((sum, day) => sum + day.quota, 0) /
    Math.max(props.days.length, 1)
  let labelEvery = 1
  if (props.days.length > 20) labelEvery = 5
  else if (props.days.length > 10) labelEvery = 2
  const hoveredDay = hovered == null ? null : props.days[hovered]

  return (
    <div className='bg-card overflow-hidden rounded-2xl border'>
      <div className='flex flex-wrap items-start justify-between gap-2 px-4 pt-4 sm:px-5'>
        <div className='text-sm font-semibold'>{t('Daily Cost')}</div>
        <div className='text-muted-foreground flex flex-wrap gap-4 text-xs'>
          {peak && (
            <span>
              {t('Highest')}
              <b className='text-foreground ml-1 font-mono font-semibold tabular-nums'>
                {shortDate(peak.date)} {formatBillAmount(peak.quota)}
              </b>
            </span>
          )}
          <span>
            {t('Daily Average')}
            <b className='text-foreground ml-1 font-mono font-semibold tabular-nums'>
              {formatBillAmount(average)}
            </b>
          </span>
        </div>
      </div>
      <div className='relative px-4 pt-6 pb-3 sm:px-5'>
        <div
          className='flex items-end gap-[3px] border-b sm:gap-1.5'
          style={{ height: CHART_HEIGHT }}
          onMouseLeave={() => setHovered(null)}
        >
          {props.days.map((day, index) => {
            const active = hovered === index || props.selectedDate === day.date
            const height = max > 0 ? (day.quota / max) * CHART_HEIGHT : 0
            return (
              <button
                key={day.date}
                type='button'
                aria-label={`${day.date} ${formatBillAmount(day.quota)}`}
                aria-pressed={props.selectedDate === day.date}
                className='group relative flex h-full min-w-0 flex-1 cursor-pointer items-end rounded-t-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'
                onMouseEnter={() => setHovered(index)}
                onFocus={() => setHovered(index)}
                onBlur={() => setHovered(null)}
                onClick={() => props.onSelectDate(day.date)}
              >
                <span
                  className={cn(
                    'bg-primary w-full rounded-t-[4px] transition-opacity',
                    active ? 'opacity-100' : 'opacity-45'
                  )}
                  style={{ height: Math.max(height, day.quota > 0 ? 2 : 1) }}
                />
              </button>
            )
          })}
        </div>
        <div className='text-muted-foreground mt-1.5 flex gap-[3px] text-[10px] sm:gap-1.5'>
          {props.days.map((day, index) => (
            <span key={day.date} className='min-w-0 flex-1 text-center'>
              {(props.days.length - 1 - index) % labelEvery === 0
                ? shortDate(day.date)
                : ''}
            </span>
          ))}
        </div>
        {hoveredDay && hovered != null && (
          <div
            className='bg-foreground text-background pointer-events-none absolute top-0 z-10 -translate-x-1/2 rounded-lg px-2.5 py-1.5 text-xs whitespace-nowrap shadow-md'
            style={{
              left: `clamp(70px, ${((hovered + 0.5) / props.days.length) * 100}%, calc(100% - 70px))`,
            }}
          >
            <div>{hoveredDay.date}</div>
            <div className='font-mono font-semibold tabular-nums'>
              {formatBillAmount(hoveredDay.quota)}
              <span className='ml-1.5 font-sans font-normal opacity-75'>
                {t('{{value}} requests', {
                  value: formatNumber(hoveredDay.count, locale),
                })}
              </span>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

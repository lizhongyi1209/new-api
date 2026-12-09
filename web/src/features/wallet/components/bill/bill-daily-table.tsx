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
import { ChevronDown, ChevronRight } from 'lucide-react'
import { Fragment, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatCompactNumber, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { formatBillAmount, type BillDayTotal } from '../../lib/bill'
import type { BillModelUsage } from '../../types'

interface BillDailyTableProps {
  /** Oldest first, as returned by buildBillDays */
  days: BillDayTotal[]
  today: string
  openDate: string | null
  onToggleDate: (date: string) => void
}

const COLLAPSED_DAYS = 7

function TokenUsage(props: { usage: BillModelUsage; locale?: string }) {
  const { t } = useTranslation()
  const parts = [
    { label: t('Input'), value: props.usage.prompt_tokens, dot: 'bg-chart-1' },
    { label: t('Output'), value: props.usage.completion_tokens, dot: 'bg-chart-2' },
    { label: t('Cache Read'), value: props.usage.cache_read_tokens, dot: 'bg-chart-5' },
    { label: t('Cache Write'), value: props.usage.cache_creation_tokens, dot: 'bg-chart-3' },
  ].filter((part) => part.value > 0)
  if (parts.length === 0) return null
  return (
    <div className='text-muted-foreground mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-[11px]'>
      {parts.map((part) => (
        <span key={part.label} className='inline-flex items-center gap-1'>
          <span className={cn('size-1.5 rounded-full', part.dot)} />
          {part.label}
          <span className='text-foreground font-mono tabular-nums'>
            {formatCompactNumber(part.value, props.locale)}
          </span>
        </span>
      ))}
    </div>
  )
}

/** Newest day first; a day opens into its per-model charges. */
export function BillDailyTable(props: BillDailyTableProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [showAll, setShowAll] = useState(false)
  const openRowRef = useRef<HTMLTableRowElement>(null)
  const newestFirst = [...props.days].reverse()
  const openIndex = newestFirst.findIndex((day) => day.date === props.openDate)
  const rows =
    showAll || openIndex >= COLLAPSED_DAYS
      ? newestFirst
      : newestFirst.slice(0, COLLAPSED_DAYS)
  const kindLabel = { text: t('Text'), image: t('Image'), video: t('Video') }

  // Bring a day picked on the chart into view, but leave the page where it
  // is on first render, when today starts open.
  const mountedRef = useRef(false)
  useEffect(() => {
    if (!mountedRef.current) {
      mountedRef.current = true
      return
    }
    openRowRef.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }, [props.openDate])

  return (
    <div className='bg-card overflow-hidden rounded-2xl border'>
      <div className='px-4 pt-4 pb-3 text-sm font-semibold sm:px-5'>
        {t('Daily Details')}
      </div>
      <table className='w-full text-sm'>
        <thead>
          <tr className='bg-muted/60 text-muted-foreground border-y text-xs'>
            <th className='px-4 py-2 text-left font-medium sm:px-5'>{t('Date')}</th>
            <th className='px-3 py-2 text-right font-medium whitespace-nowrap'>
              {t('Requests')}
            </th>
            <th className='px-4 py-2 text-right font-medium sm:px-5'>{t('Cost')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((day) => {
            const open = day.date === props.openDate
            return (
              <Fragment key={day.date}>
                <tr
                  ref={open ? openRowRef : undefined}
                  className={cn(
                    'cursor-pointer border-b transition-colors',
                    open ? 'bg-accent' : 'hover:bg-muted/60'
                  )}
                  onClick={() => props.onToggleDate(day.date)}
                >
                  <td className='px-4 py-2.5 font-mono sm:px-5'>
                    <button
                      type='button'
                      aria-expanded={open}
                      className='inline-flex items-center gap-1.5 focus-visible:outline-2 focus-visible:outline-ring'
                      onClick={(event) => {
                        event.stopPropagation()
                        props.onToggleDate(day.date)
                      }}
                    >
                      {open ? (
                        <ChevronDown className='text-muted-foreground size-3.5' />
                      ) : (
                        <ChevronRight className='text-muted-foreground size-3.5' />
                      )}
                      {day.date}
                      {day.date === props.today && (
                        <span className='text-muted-foreground rounded-full border px-1.5 font-sans text-[11px]'>
                          {t('Today')}
                        </span>
                      )}
                    </button>
                  </td>
                  <td className='px-3 py-2.5 text-right tabular-nums'>
                    {formatNumber(day.count, locale)}
                  </td>
                  <td className='px-4 py-2.5 text-right font-mono font-semibold tabular-nums sm:px-5'>
                    {formatBillAmount(day.quota)}
                  </td>
                </tr>
                {open &&
                  day.models.map((usage) => (
                    <tr key={usage.model_name} className='bg-muted/30 border-b text-xs'>
                      <td className='py-2 pr-3 pl-9 sm:pl-10'>
                        <span className='font-mono break-all'>{usage.model_name}</span>
                        {usage.kind === 'text' ? (
                          <TokenUsage usage={usage} locale={locale} />
                        ) : (
                          <span className='text-muted-foreground ml-2 rounded-full border px-1.5 text-[11px] whitespace-nowrap'>
                            {kindLabel[usage.kind]}
                          </span>
                        )}
                      </td>
                      <td className='px-3 py-2 text-right align-top tabular-nums'>
                        {formatNumber(usage.count, locale)}
                      </td>
                      <td className='px-4 py-2 text-right align-top font-mono tabular-nums sm:px-5'>
                        {formatBillAmount(usage.quota)}
                      </td>
                    </tr>
                  ))}
              </Fragment>
            )
          })}
        </tbody>
      </table>
      {newestFirst.length > COLLAPSED_DAYS && (
        <button
          type='button'
          className='text-muted-foreground hover:bg-muted hover:text-foreground w-full py-2.5 text-xs transition-colors'
          onClick={() => setShowAll((value) => !value)}
        >
          {showAll
            ? t('Show less')
            : t('Show all {{count}} days', { count: newestFirst.length })}
        </button>
      )}
    </div>
  )
}

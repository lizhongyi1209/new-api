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

import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { formatBillAmount } from '../../lib/bill'
import type { BillShare } from '../../types'

type BreakdownDimension = 'model' | 'key' | 'group'

interface BillBreakdownProps {
  models: BillShare[]
  tokens: BillShare[]
  groups: BillShare[]
}

const COLLAPSED_ROWS = 8

/** Net spending of the range split by model, API key or group. */
export function BillBreakdown(props: BillBreakdownProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [dimension, setDimension] = useState<BreakdownDimension>('model')
  const [expanded, setExpanded] = useState(false)
  const sources: Record<BreakdownDimension, BillShare[]> = {
    model: props.models,
    key: props.tokens,
    group: props.groups,
  }
  const items = sources[dimension].filter((item) => item.quota > 0)
  const shown = expanded ? items : items.slice(0, COLLAPSED_ROWS)
  const max = items[0]?.quota ?? 0

  return (
    <div className='bg-card overflow-hidden rounded-2xl border'>
      <div className='flex flex-wrap items-center justify-between gap-2 px-4 pt-4 pb-2 sm:px-5'>
        <div className='text-sm font-semibold'>{t('Cost Breakdown')}</div>
        <Tabs
          value={dimension}
          onValueChange={(value) => {
            setDimension(value as BreakdownDimension)
            setExpanded(false)
          }}
        >
          <TabsList>
            <TabsTrigger value='model'>{t('By Model')}</TabsTrigger>
            <TabsTrigger value='key'>{t('By API Key')}</TabsTrigger>
            <TabsTrigger value='group'>{t('By Group')}</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>
      {items.length === 0 ? (
        <div className='text-muted-foreground px-5 py-10 text-center text-sm'>
          {t('No data available')}
        </div>
      ) : (
        <div className='flex flex-col gap-2 px-4 pt-1 pb-4 sm:px-5'>
          {shown.map((item) => (
            <div
              key={item.name}
              className='grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 text-xs sm:grid-cols-[minmax(0,16rem)_minmax(0,1fr)_4.5rem_6rem]'
            >
              <span
                className='text-muted-foreground truncate font-mono'
                title={item.name}
              >
                {item.name || t('Default')}
              </span>
              <span className='bg-muted hidden h-4 overflow-hidden rounded-[5px] sm:block'>
                <span
                  className='bg-primary block h-full rounded-[5px]'
                  style={{ width: `${max > 0 ? (item.quota / max) * 100 : 0}%` }}
                />
              </span>
              <span className='text-muted-foreground hidden text-right tabular-nums sm:block'>
                {t('{{value}} requests', {
                  value: formatNumber(item.count, locale),
                })}
              </span>
              <span className='text-right font-mono font-semibold tabular-nums'>
                {formatBillAmount(item.quota)}
              </span>
            </div>
          ))}
        </div>
      )}
      {items.length > COLLAPSED_ROWS && (
        <button
          type='button'
          className='text-muted-foreground hover:bg-muted hover:text-foreground w-full border-t py-2.5 text-xs transition-colors'
          onClick={() => setExpanded((value) => !value)}
        >
          {expanded
            ? t('Show less')
            : t('Show all {{count}} items', { count: items.length })}
        </button>
      )}
    </div>
  )
}

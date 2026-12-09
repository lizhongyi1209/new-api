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
import { Download } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { downloadCsv, toCsvLine } from '@/features/usage-logs/lib/export'
import { toIntlLocale } from '@/i18n/languages'
import { formatCompactNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getUserBill } from '../../api'
import {
  BILL_RANGE_DAYS,
  buildBillDays,
  formatBillAmount,
  getBillRange,
  type BillRangeDays,
} from '../../lib/bill'
import type { BillShare } from '../../types'
import { BillBreakdown } from './bill-breakdown'
import { BillDailyChart } from './bill-daily-chart'
import { BillDailyTable } from './bill-daily-table'

interface SummaryLine {
  label: string
  value: string
  dot: string
}

function SummaryCard(props: { title: string; value: string; lines: SummaryLine[] }) {
  return (
    <div className='bg-card flex min-w-0 flex-col gap-2.5 rounded-2xl border p-4 sm:p-5'>
      <div className='text-muted-foreground text-xs'>{props.title}</div>
      <div className='font-mono text-2xl font-bold tracking-tight tabular-nums'>
        {props.value}
      </div>
      <div className='flex flex-col gap-1 border-t pt-2.5 text-xs'>
        {props.lines.map((line) => (
          <div key={line.label} className='flex items-center justify-between gap-2'>
            <span className='text-muted-foreground inline-flex items-center gap-1.5'>
              <span className={cn('size-1.5 rounded-full', line.dot)} />
              {line.label}
            </span>
            <span className='font-mono font-semibold tabular-nums'>{line.value}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

/** The wallet's bill tab: net daily spending and where it went. */
interface UserBillProps {
  /** Shown first in the toolbar row, e.g. the wallet's tab switch */
  leading?: ReactNode
}

export function UserBill(props: UserBillProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [rangeDays, setRangeDays] = useState<BillRangeDays>(7)
  const range = useMemo(() => getBillRange(rangeDays), [rangeDays])
  const today = range.dates.at(-1) ?? ''
  const [openDate, setOpenDate] = useState<string | null>(today)

  const billQuery = useQuery({
    queryKey: ['wallet', 'bill', rangeDays, range.startTimestamp],
    queryFn: async () => {
      const res = await getUserBill({
        start_timestamp: range.startTimestamp,
        end_timestamp: range.endTimestamp,
        tz_offset: range.tzOffset,
      })
      if (!res.success || !res.data) throw new Error(res.message || 'bill')
      return res.data
    },
    staleTime: 60_000,
  })

  const days = useMemo(
    () => buildBillDays(billQuery.data, range.dates),
    [billQuery.data, range.dates]
  )
  const summary = useMemo(() => {
    const totals = { quota: 0, text: 0, image: 0, video: 0, input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }
    const models = new Map<string, BillShare>()
    for (const day of days) {
      for (const usage of day.models) {
        totals.quota += usage.quota
        totals[usage.kind] += usage.quota
        totals.input += usage.prompt_tokens
        totals.output += usage.completion_tokens
        totals.cacheRead += usage.cache_read_tokens
        totals.cacheWrite += usage.cache_creation_tokens
        const share = models.get(usage.model_name) ?? { name: usage.model_name, count: 0, quota: 0 }
        share.count += usage.count
        share.quota += usage.quota
        models.set(usage.model_name, share)
      }
    }
    return {
      totals,
      models: [...models.values()].sort((a, b) => b.quota - a.quota),
    }
  }, [days])

  const exportCsv = () => {
    const lines = [
      toCsvLine([t('Date'), t('Model'), t('Type'), t('Requests'), t('Input'), t('Output'), t('Cache Read'), t('Cache Write'), t('Cost')]),
    ]
    const kindLabel = { text: t('Text'), image: t('Image'), video: t('Video') }
    for (const day of days) {
      for (const usage of day.models) {
        lines.push(
          toCsvLine([
            day.date,
            usage.model_name,
            kindLabel[usage.kind],
            String(usage.count),
            String(usage.prompt_tokens),
            String(usage.completion_tokens),
            String(usage.cache_read_tokens),
            String(usage.cache_creation_tokens),
            formatBillAmount(usage.quota),
          ])
        )
      }
    }
    downloadCsv(`bill-${range.dates[0]}-${today}.csv`, lines)
  }

  const { totals } = summary
  const tokens = (value: number) => formatCompactNumber(value, locale)

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
        {props.leading}
        <Tabs
          value={String(rangeDays)}
          onValueChange={(value) => {
            setRangeDays(Number(value) as BillRangeDays)
            setOpenDate(today)
          }}
        >
          <TabsList>
            {BILL_RANGE_DAYS.map((value) => (
              <TabsTrigger key={value} value={String(value)}>
                {t('{{count}} days', { count: value })}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        </div>
        <div className='flex items-center gap-2'>
          <span className='text-muted-foreground font-mono text-xs tabular-nums'>
            {range.dates[0]} – {today}
          </span>
          <Button
            variant='outline'
            size='sm'
            disabled={!billQuery.data}
            onClick={exportCsv}
          >
            <Download />
            {t('Export CSV')}
          </Button>
        </div>
      </div>

      {billQuery.isLoading && (
        <div className='grid gap-4 md:grid-cols-2'>
          <Skeleton className='h-44 rounded-2xl' />
          <Skeleton className='h-44 rounded-2xl' />
          <Skeleton className='h-64 rounded-2xl md:col-span-2' />
        </div>
      )}
      {billQuery.isError && (
        <div className='text-muted-foreground rounded-2xl border px-5 py-10 text-center text-sm'>
          {t('Failed to load data')}
          <Button variant='link' size='sm' onClick={() => billQuery.refetch()}>
            {t('Retry')}
          </Button>
        </div>
      )}
      {billQuery.isSuccess && (
        <>
          <div className='grid gap-4 md:grid-cols-2'>
            <SummaryCard
              title={t('Total Cost')}
              value={formatBillAmount(totals.quota)}
              lines={[
                { label: t('Text'), value: formatBillAmount(totals.text), dot: 'bg-chart-1' },
                { label: t('Image'), value: formatBillAmount(totals.image), dot: 'bg-chart-3' },
                { label: t('Video'), value: formatBillAmount(totals.video), dot: 'bg-chart-4' },
              ]}
            />
            <SummaryCard
              title={t('Total Tokens')}
              value={tokens(totals.input + totals.output)}
              lines={[
                { label: t('Input'), value: tokens(totals.input), dot: 'bg-chart-1' },
                { label: t('Output'), value: tokens(totals.output), dot: 'bg-chart-2' },
                { label: t('Cache Read'), value: tokens(totals.cacheRead), dot: 'bg-chart-5' },
                { label: t('Cache Write'), value: tokens(totals.cacheWrite), dot: 'bg-chart-3' },
              ]}
            />
          </div>
          <BillDailyChart
            days={days}
            selectedDate={openDate}
            onSelectDate={(date) => setOpenDate((current) => (current === date ? null : date))}
          />
          <BillBreakdown
            models={summary.models}
            tokens={billQuery.data?.tokens ?? []}
            groups={billQuery.data?.groups ?? []}
          />
          <BillDailyTable
            days={days}
            today={today}
            openDate={openDate}
            onToggleDate={(date) => setOpenDate((current) => (current === date ? null : date))}
          />
        </>
      )}
    </div>
  )
}

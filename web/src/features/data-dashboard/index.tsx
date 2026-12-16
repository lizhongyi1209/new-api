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
import { Download, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import { formatBillAmount } from '@/features/wallet/lib/bill'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { ChannelHealthPanel, FlowPanel, UserRankPanel } from './admin'
import { getDashboard } from './api'
import { dashboardCsv, defaultGranularity, presetQuery } from './lib'
import { PerfPanel } from './perf'
import { BreakdownPanel, DayTable, KpiCards, TrendPanel } from './sections'
import type { Granularity, RangePreset } from './types'
import { Segmented } from './ui'

const ONBOARDING_KEY = 'dashboard_onboarding_dismissed'

function readDismissed() {
  try {
    return window.localStorage.getItem(ONBOARDING_KEY) === '1'
  } catch {
    return false
  }
}

/**
 * The console home: spending, usage, call performance and (for
 * administrators) the whole site, for one time range.
 */
export function DataDashboard() {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const isAdmin = (user?.role ?? 0) >= ROLE.ADMIN
  const [scope, setScope] = useState<'site' | 'self'>(isAdmin ? 'site' : 'self')
  const siteWide = isAdmin && scope === 'site'
  const [preset, setPreset] = useState<RangePreset>('7d')
  const [custom, setCustom] = useState<{ start?: Date; end?: Date }>({})
  const [granularityChoice, setGranularity] = useState<Granularity | null>(null)
  const [pickedDate, setPickedDate] = useState<string>()
  const [perfUser, setPerfUser] = useState(0)
  const [onboardingDismissed, setOnboardingDismissed] = useState(readDismissed)

  // Recomputed when the range changes, so "now" moves with each choice.
  const query = useMemo(() => presetQuery(preset, custom), [preset, custom])
  const granularity = granularityChoice ?? defaultGranularity(query)

  const { data, isLoading } = useQuery({
    queryKey: ['data-dashboard', 'main', query, siteWide],
    queryFn: () => getDashboard(query, siteWide),
  })
  // The balance estimate always looks at the user's own last 7 days.
  const weekQuery = useMemo(() => presetQuery('7d', {}), [])
  const { data: week } = useQuery({
    queryKey: ['data-dashboard', 'week', weekQuery],
    queryFn: () => getDashboard(weekQuery, false),
    enabled: !siteWide,
  })
  const dailySpend = week ? week.totals.quota / 7 : 0
  const balance = {
    quota: user?.quota ?? 0,
    usedQuota: user?.used_quota ?? 0,
    daysLeft:
      dailySpend > 0 ? Math.floor((user?.quota ?? 0) / dailySpend) : null,
  }

  const rangeLabels: Record<RangePreset, string> = {
    '24h': t('24 hours'),
    '7d': t('7 days'),
    '14d': t('14 days'),
    '30d': t('30 days'),
    custom: t('Custom'),
  }
  const showOnboarding =
    !onboardingDismissed && !siteWide && (user?.request_count ?? 0) === 0

  const exportCsv = () => {
    if (!data) return
    const blob = new Blob([`\ufeff${dashboardCsv(data, formatBillAmount)}`], {
      type: 'text/csv;charset=utf-8',
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `dashboard-${preset}.csv`
    link.click()
    URL.revokeObjectURL(url)
  }

  const pickDate = (date: string) => {
    setPickedDate(date)
    window.requestAnimationFrame(() =>
      document
        .querySelector(`#dashboard-day-${date}`)
        ?.scrollIntoView({ behavior: 'smooth', block: 'center' })
    )
  }

  return (
    <div className='h-full overflow-y-auto'>
      <div className='mx-auto flex w-full max-w-[1600px] flex-col gap-4 px-4 py-5 sm:px-6'>
        <header className='flex flex-wrap items-center gap-3'>
          <h1 className='text-lg font-bold'>{t('Dashboard')}</h1>
          <div className='ms-auto flex flex-wrap items-center gap-2'>
            {isAdmin && (
              <Segmented
                label={t('Scope')}
                value={scope}
                onChange={setScope}
                options={[
                  { value: 'site', label: t('Whole site') },
                  { value: 'self', label: t('Only me') },
                ]}
              />
            )}
            <Segmented
              label={t('Time range')}
              value={preset}
              onChange={(value) => {
                setPreset(value)
                setGranularity(null)
                setPickedDate(undefined)
              }}
              options={(Object.keys(rangeLabels) as RangePreset[]).map(
                (value) => ({ value, label: rangeLabels[value] })
              )}
            />
            {preset === 'custom' && (
              <CompactDateTimeRangePicker
                start={custom.start}
                end={custom.end}
                onChange={setCustom}
              />
            )}
            <Button
              variant='outline'
              size='sm'
              onClick={exportCsv}
              disabled={!data}
            >
              <Download className='size-4' />
              {t('Export CSV')}
            </Button>
          </div>
        </header>

        {showOnboarding && (
          <div className='flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border border-dashed border-blue-300 bg-blue-50 px-4 py-3 text-[13px] dark:border-blue-800 dark:bg-blue-950/40'>
            <span className='font-semibold'>{t('Getting started')}</span>
            <Link to='/keys' className='hover:underline'>
              ① {t('Create an API key')}
            </Link>
            <Link to='/wallet' className='hover:underline'>
              ② {t('Top up')}
            </Link>
            <Link to='/pricing' className='hover:underline'>
              ③ {t('Try a model in the model square')}
            </Link>
            <span>④ {t('Send your first request')}</span>
            <button
              type='button'
              aria-label={t('Close')}
              className='text-muted-foreground hover:text-foreground ms-auto cursor-pointer'
              onClick={() => {
                setOnboardingDismissed(true)
                try {
                  window.localStorage.setItem(ONBOARDING_KEY, '1')
                } catch {
                  // A private window may refuse storage; hiding still works.
                }
              }}
            >
              <X className='size-4' />
            </button>
          </div>
        )}

        {isLoading || !data ? (
          <div className='grid gap-3'>
            <Skeleton className='h-28 w-full' />
            <Skeleton className='h-72 w-full' />
            <Skeleton className='h-64 w-full' />
          </div>
        ) : (
          <>
            <KpiCards
              data={data}
              query={query}
              siteWide={siteWide}
              balance={balance}
              rangeLabel={rangeLabels[preset]}
            />
            <div className='grid gap-3 xl:grid-cols-[minmax(0,1.7fr)_minmax(0,1fr)]'>
              <TrendPanel
                data={data}
                query={query}
                granularity={granularity}
                onGranularityChange={setGranularity}
                onPickDate={pickDate}
              />
              <BreakdownPanel data={data} siteWide={siteWide} />
            </div>
            <PerfPanel
              query={query}
              userId={siteWide ? perfUser : undefined}
              userPicker={
                siteWide ? (
                  <select
                    aria-label={t('User')}
                    value={perfUser}
                    onChange={(event) =>
                      setPerfUser(Number(event.target.value))
                    }
                    className='bg-background h-8 rounded-lg border px-2 text-[12.5px]'
                  >
                    <option value={0}>{t('Whole site')}</option>
                    {(data.user_rank ?? []).map((rank) => (
                      <option key={rank.user_id} value={rank.user_id}>
                        {rank.username || `#${rank.user_id}`}
                      </option>
                    ))}
                  </select>
                ) : undefined
              }
            />
            {siteWide && (
              <>
                <div className='grid gap-3 xl:grid-cols-2'>
                  <ChannelHealthPanel query={query} />
                  <UserRankPanel data={data} />
                </div>
                <FlowPanel data={data} />
              </>
            )}
            <DayTable
              data={data}
              siteWide={siteWide}
              highlightDate={pickedDate}
            />
          </>
        )}
      </div>
    </div>
  )
}

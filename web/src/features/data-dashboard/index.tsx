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

import { FlowPanel, UserRankPanel } from './admin'
import { getDashboard, useFailures } from './api'
import { FailuresPanel } from './failures'
import {
  dashboardCsv,
  defaultGranularity,
  FAILURES_SECTION_ID,
  presetQuery,
} from './lib'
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
  // An administrator can open one user's dashboard from the rankings.
  const [focusUser, setFocusUser] = useState<{ id: number; name: string }>()
  const siteWide = isAdmin && scope === 'site' && !focusUser
  // undefined = the signed-in user's own endpoints; 0 = the whole site.
  let viewUserId: number | undefined
  if (focusUser) viewUserId = focusUser.id
  else if (siteWide) viewUserId = 0
  const [preset, setPreset] = useState<RangePreset>('7d')
  const [custom, setCustom] = useState<{ start?: Date; end?: Date }>({})
  const [granularityChoice, setGranularity] = useState<Granularity | null>(null)
  const [pickedDate, setPickedDate] = useState<string>()
  const [onboardingDismissed, setOnboardingDismissed] = useState(readDismissed)

  // Recomputed when the range changes, so "now" moves with each choice.
  const query = useMemo(() => presetQuery(preset, custom), [preset, custom])
  const granularity = granularityChoice ?? defaultGranularity(query)

  const { data, isLoading } = useQuery({
    queryKey: ['data-dashboard', 'main', query, viewUserId],
    queryFn: () => getDashboard(query, viewUserId),
  })
  const { data: failures } = useFailures(query, 'reason', viewUserId)
  // The balance estimate always looks at the user's own last 7 days.
  const weekQuery = useMemo(() => presetQuery('7d', {}), [])
  const { data: week } = useQuery({
    queryKey: ['data-dashboard', 'week', weekQuery],
    queryFn: () => getDashboard(weekQuery),
    enabled: viewUserId === undefined,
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
    !onboardingDismissed &&
    viewUserId === undefined &&
    (user?.request_count ?? 0) === 0

  const exportCsv = () => {
    if (!data) return
    const blob = new Blob([`\ufeff${dashboardCsv(data, formatBillAmount)}`], {
      type: 'text/csv;charset=utf-8',
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `dashboard-${focusUser ? `${focusUser.name}-` : ''}${preset}.csv`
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
        <header
          id='dashboard-top'
          className='flex flex-wrap items-center gap-3'
        >
          <h1 className='text-lg font-bold'>{t('Dashboard')}</h1>
          <div className='ms-auto flex flex-wrap items-center gap-2'>
            {focusUser && (
              <span className='flex items-center gap-1.5 rounded-lg border border-blue-200 bg-blue-50 py-1 ps-2.5 pe-1 text-[12.5px] text-blue-800 dark:border-blue-900 dark:bg-blue-950/50 dark:text-blue-200'>
                {t('Viewing: {{name}}', { name: focusUser.name })}
                <button
                  type='button'
                  aria-label={t('Back to the whole site')}
                  className='cursor-pointer rounded p-0.5 hover:bg-blue-100 dark:hover:bg-blue-900'
                  onClick={() => setFocusUser(undefined)}
                >
                  <X className='size-3.5' />
                </button>
              </span>
            )}
            {isAdmin && !focusUser && (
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
              balance={viewUserId === undefined ? balance : undefined}
              failures={failures}
              onOpenFailures={() =>
                document
                  .querySelector(`#${FAILURES_SECTION_ID}`)
                  ?.scrollIntoView({ behavior: 'smooth', block: 'start' })
              }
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
            <PerfPanel query={query} userId={viewUserId} />
            <FailuresPanel
              query={query}
              data={data}
              siteWide={isAdmin && scope === 'site'}
              userId={viewUserId}
            />
            {siteWide && (
              <div className='grid gap-3 xl:grid-cols-2'>
                <UserRankPanel
                  data={data}
                  onPickUser={(picked) => {
                    setFocusUser(picked)
                    document
                      .querySelector('#dashboard-top')
                      ?.scrollIntoView({ block: 'start' })
                  }}
                />
                <FlowPanel data={data} />
              </div>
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

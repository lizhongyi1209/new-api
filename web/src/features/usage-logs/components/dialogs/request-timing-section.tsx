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
import { Timer } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import {
  formatTimingSeconds,
  storageLabel,
  type RequestTiming,
  type RequestTimingOwner,
} from '../../lib/request-timing'
import { DetailSection } from './log-detail-layout'

const OWNER_BAR: Record<RequestTimingOwner, string> = {
  client: 'bg-violet-500',
  gateway: 'bg-sky-500',
  transfer: 'bg-teal-500',
  upstream: 'bg-amber-400',
  storage: 'bg-emerald-500',
  finish: 'bg-slate-400',
}

const OWNER_LABEL: Record<RequestTimingOwner, string> = {
  client: 'Client',
  gateway: 'Gateway',
  transfer: 'Transfer to upstream',
  upstream: 'Upstream',
  storage: 'Result storage',
  finish: 'Finish',
}

function formatBytes(bytes: number): string {
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`
  return `${Math.max(1, Math.round(bytes / 1024))} KB`
}

export function RequestTimingSection(props: { timing: RequestTiming }) {
  const { t } = useTranslation()
  const { timing } = props
  const total = Math.max(timing.totalSeconds, 0.01)
  const slowest = timing.stages.reduce((a, b) =>
    b.seconds > a.seconds ? b : a
  )
  const owners = [...new Set(timing.stages.map((s) => s.owner))]

  return (
    <DetailSection
      icon={<Timer />}
      iconTone='info'
      label={t('Request timing (admin only)')}
    >
      <div className='space-y-3'>
        <div className='flex flex-wrap items-baseline justify-between gap-2'>
          <span className='text-xs'>
            {t('Total')}{' '}
            <span className='font-mono text-sm font-semibold tabular-nums'>
              {formatTimingSeconds(timing.totalSeconds)}
            </span>
          </span>
          <span className='rounded-full bg-amber-100 px-2 py-0.5 text-[11px] text-amber-800 dark:bg-amber-950/40 dark:text-amber-300'>
            {t('Slowest')}: {slowest.label} ·{' '}
            {formatTimingSeconds(slowest.seconds)} (
            {Math.round((slowest.seconds / total) * 100)}%)
          </span>
        </div>

        <div
          className='bg-muted flex h-5 w-full overflow-hidden rounded'
          role='img'
          aria-label={t('Request timing (admin only)')}
        >
          {timing.stages.map((stage) => (
            <div
              key={stage.key}
              title={`${stage.label} ${formatTimingSeconds(stage.seconds)}`}
              className={cn(
                'h-full border-r border-white/60 last:border-r-0 dark:border-black/40',
                stage.seconds > 0 && 'min-w-[3px]',
                OWNER_BAR[stage.owner]
              )}
              style={{ flexGrow: stage.seconds, flexBasis: 0 }}
            />
          ))}
        </div>

        <div className='text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 text-[11px]'>
          {owners.map((owner) => (
            <span key={owner} className='flex items-center gap-1'>
              <span className={cn('size-2 rounded-sm', OWNER_BAR[owner])} />
              {t(OWNER_LABEL[owner])}
            </span>
          ))}
        </div>

        <div className='overflow-x-auto'>
          <table className='w-full min-w-[22rem] text-xs'>
            <tbody>
              {timing.stages.map((stage) => {
                const share = (stage.seconds / total) * 100
                return (
                  <tr
                    key={stage.key}
                    className={cn(
                      'border-b last:border-b-0',
                      stage === slowest && 'bg-amber-50 dark:bg-amber-950/20'
                    )}
                  >
                    <td className='py-1.5 pr-2 align-top whitespace-nowrap'>
                      <span
                        className={cn(
                          'mr-1.5 inline-block size-2 rounded-sm',
                          OWNER_BAR[stage.owner]
                        )}
                      />
                      {stage.label}
                    </td>
                    <td className='text-muted-foreground py-1.5 pr-2 align-top'>
                      {stage.detail}
                      {stage.bytes != null && stage.bytes > 0 && (
                        <span
                          className={cn('font-mono', stage.detail && 'ml-1')}
                        >
                          {stage.detail && '· '}
                          {formatBytes(stage.bytes)}
                          {stage.seconds > 0.05 &&
                            ` · ${formatBytes(stage.bytes / stage.seconds)}/s`}
                        </span>
                      )}
                    </td>
                    <td className='py-1.5 pr-2 text-right align-top font-mono whitespace-nowrap tabular-nums'>
                      {formatTimingSeconds(stage.seconds)}
                    </td>
                    <td className='w-16 py-1.5 align-top'>
                      <div className='bg-muted mt-1 h-1.5 overflow-hidden rounded-full'>
                        <div
                          className={cn('h-full', OWNER_BAR[stage.owner])}
                          style={{ width: `${Math.min(100, share)}%` }}
                        />
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>

        {timing.storage && (
          <p className='text-xs'>
            <span className='text-muted-foreground'>
              {t('Result storage')}:{' '}
            </span>
            {storageLabel(t, timing.storage)}
          </p>
        )}

        {timing.unmeasured.length > 0 && (
          <p className='text-muted-foreground border-t pt-2 text-[11px] leading-relaxed'>
            {t('Not measurable on the server')}:{' '}
            {timing.unmeasured.join(' · ')}
          </p>
        )}
      </div>
    </DetailSection>
  )
}

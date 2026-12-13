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
import { CodeXml } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { REASONING_EFFORT_OPTIONS } from '../lib/reasoning-effort'
import type { ProbeRun } from '../types'
import { HourStrip } from './hour-strip'
import { ProbeFrame } from './probe-frame'
import { STATUS_META } from './status'

type ProbeCardProps = {
  run: ProbeRun
  onViewSource: (run: ProbeRun, html: string) => void
}

export function ProbeCard(props: ProbeCardProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const run = props.run
  const status = STATUS_META[run.status]

  const html = useQuery({
    queryKey: ['model-probe-html', run.htmlUrl],
    queryFn: async () => {
      const response = await fetch(run.htmlUrl as string)
      if (!response.ok) throw new Error(`HTTP ${response.status}`)
      return response.text()
    },
    enabled: Boolean(run.htmlUrl),
    staleTime: Infinity,
  })

  const channelLabel =
    run.target.channelId === null
      ? t('Auto routing')
      : `#${run.target.channelId} ${run.channelName}`.trim()
  const effort = REASONING_EFFORT_OPTIONS.find(
    (option) => option.value === run.target.reasoningEffort
  )

  return (
    <article className='bg-card flex min-w-0 flex-col overflow-hidden rounded-xl border'>
      {run.status === 'running' && (
        <div className='bg-muted relative grid aspect-[12/7] w-full place-items-center'>
          <Skeleton className='absolute inset-0 rounded-none' />
          <span className='text-muted-foreground relative text-xs'>
            {t('Generating · {{seconds}}s', {
              seconds: run.elapsedSeconds ?? 0,
            })}
          </span>
        </div>
      )}
      {run.status !== 'running' && html.data && (
        <ProbeFrame
          html={html.data}
          title={`${run.target.model} ${channelLabel}`}
        />
      )}
      {run.status !== 'running' && !html.data && (
        <div className='bg-muted/60 text-muted-foreground grid aspect-[12/7] w-full place-items-center px-6 text-center text-xs'>
          {run.error ?? t('Loading…')}
        </div>
      )}

      <div className='flex flex-col gap-3 border-t p-4'>
        <div className='flex items-center gap-2'>
          <span className='truncate font-mono text-sm font-medium'>
            {run.target.model}
          </span>
          <Badge variant='outline' className='max-w-40 font-normal'>
            <span className='truncate'>{channelLabel}</span>
          </Badge>
          {effort?.value && (
            <Badge variant='secondary' className='font-normal'>
              {t('Reasoning: {{level}}', { level: t(effort.label) })}
            </Badge>
          )}
          <span
            className={cn(
              'ms-auto flex shrink-0 items-center gap-1.5 text-xs font-medium',
              status.text
            )}
          >
            <span
              className={cn('size-1.5 rounded-full', status.dot)}
              aria-hidden='true'
            />
            {t(status.label)}
          </span>
        </div>

        {run.status !== 'running' && (
          <dl className='grid grid-cols-3 gap-2 text-xs tabular-nums'>
            <div className='flex flex-col gap-0.5'>
              <dt className='text-muted-foreground'>{t('Duration')}</dt>
              <dd className='text-foreground text-sm font-medium'>
                {t('{{seconds}}s', { seconds: run.latencySeconds ?? 0 })}
              </dd>
            </div>
            <div className='flex flex-col gap-0.5'>
              <dt className='text-muted-foreground'>{t('Tokens in / out')}</dt>
              <dd className='text-foreground text-sm font-medium'>
                {formatNumber(run.promptTokens, locale)} /{' '}
                {formatNumber(run.completionTokens, locale)}
              </dd>
            </div>
            <div className='flex flex-col gap-0.5'>
              <dt className='text-muted-foreground'>{t('Cost')}</dt>
              <dd className='text-foreground text-sm font-medium'>
                ¥{(run.costCny ?? 0).toFixed(2)}
                {(run.attempts ?? 1) > 1 && (
                  <span className='text-muted-foreground ms-1 text-xs font-normal'>
                    {t('{{count}} tries', { count: run.attempts })}
                  </span>
                )}
              </dd>
            </div>
          </dl>
        )}

        <div className='flex items-end gap-3'>
          <div className='min-w-0 flex-1'>
            <HourStrip hourly={run.hourly} />
          </div>
          {html.data && (
            <Button
              variant='ghost'
              size='icon-sm'
              aria-label={t('View source')}
              title={t('View source')}
              onClick={() => props.onViewSource(run, html.data)}
            >
              <CodeXml aria-hidden='true' />
            </Button>
          )}
        </div>
      </div>
    </article>
  )
}

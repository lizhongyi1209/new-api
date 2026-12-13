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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getModelProbeRunOutput } from '../api'
import { REASONING_EFFORT_OPTIONS } from '../lib/reasoning-effort'
import { QUOTA_PER_YUAN, type TargetResult } from '../lib/runs'
import { HourStrip } from './hour-strip'
import { ProbeFrame } from './probe-frame'
import { STATUS_META } from './status'

type ProbeCardProps = {
  result: TargetResult
  onViewSource: (title: string, source: string) => void
  /** Small cards show their figures on one line. */
  compact?: boolean
}

export function ProbeCard(props: ProbeCardProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const target = props.result.target
  const latest = props.result.latest
  const running = latest?.status === 'running'
  const [picked, setPicked] = useState<number | null>(null)
  const pickedRun = props.result.hourlyRuns.find((item) => item?.id === picked)
  // A picked hour shows that result; otherwise the newest finished one stays
  // on screen while a new round runs.
  const run = pickedRun ?? props.result.finished
  const status = STATUS_META[latest?.status ?? 'idle']

  const output = useQuery({
    queryKey: ['model-probes', 'output', run?.id],
    queryFn: () => getModelProbeRunOutput(run?.id ?? 0),
    enabled: Boolean(run),
    staleTime: Infinity,
  })

  const channelId = run?.channel_id || latest?.channel_id || target.channel_id
  const channelLabel = channelId
    ? `#${channelId} ${run?.channel_name ?? ''}`.trim()
    : t('Auto routing')
  const effort = REASONING_EFFORT_OPTIONS.find(
    (option) =>
      option.value === (run ? run.reasoning_effort : target.reasoning_effort)
  )
  const html = output.data?.html ?? ''
  const source = html || output.data?.raw_text || ''

  let stage = (
    <div className='bg-muted/60 text-muted-foreground grid aspect-[12/7] w-full place-items-center px-6 text-center text-xs'>
      {t('Waiting for the first run')}
    </div>
  )
  if (!run && running) {
    stage = (
      <div className='bg-muted relative grid aspect-[12/7] w-full place-items-center'>
        <Skeleton className='absolute inset-0 rounded-none' />
        <span className='text-muted-foreground relative text-xs'>
          {t('Generating…')}
        </span>
      </div>
    )
  } else if (html) {
    stage = <ProbeFrame html={html} title={`${target.model} ${channelLabel}`} />
  } else if (run) {
    stage = (
      <div className='bg-muted/60 text-muted-foreground grid aspect-[12/7] w-full place-items-center px-6 text-center text-xs'>
        {run.error || t('Loading…')}
      </div>
    )
  }

  const finishedAt = run ? new Date(run.updated_at * 1000) : null
  const finishedLabel = finishedAt
    ? `${String(finishedAt.getMonth() + 1).padStart(2, '0')}-${String(finishedAt.getDate()).padStart(2, '0')} ${String(finishedAt.getHours()).padStart(2, '0')}:${String(finishedAt.getMinutes()).padStart(2, '0')}`
    : ''
  const hasFigures = Boolean(run && run.attempts > 0)

  return (
    <article className='bg-card flex min-w-0 flex-col overflow-hidden rounded-xl border'>
      <div className='relative'>
        {stage}
        {running && run && !pickedRun && (
          <span className='bg-background/90 text-foreground absolute top-2 right-2 flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs shadow-sm'>
            <span
              className='size-1.5 animate-pulse rounded-full bg-sky-500'
              aria-hidden='true'
            />
            {t('New round running')}
          </span>
        )}
      </div>
      <div
        className={cn(
          'flex flex-col border-t',
          props.compact ? 'gap-2 p-3' : 'gap-3 p-4'
        )}
      >
        <div className='flex min-w-0 flex-col gap-1.5'>
          <div className='flex min-w-0 items-center gap-2'>
            <span className='truncate font-mono text-sm font-medium'>
              {target.model}
            </span>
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
              {t(latest ? status.label : 'Not run yet')}
            </span>
          </div>
          <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
            <Badge variant='outline' className='max-w-full font-normal'>
              <span className='truncate'>{channelLabel}</span>
            </Badge>
            {run?.api_format === 'gemini' && (
              <Badge variant='secondary' className='font-normal'>
                {t('Gemini native')}
              </Badge>
            )}
            {effort?.value && (
              <Badge variant='secondary' className='font-normal'>
                {t('Reasoning: {{level}}', { level: t(effort.label) })}
              </Badge>
            )}
          </div>
        </div>

        {props.compact && run && hasFigures && (
          <p className='text-muted-foreground truncate text-xs tabular-nums'>
            {t('{{seconds}}s', { seconds: Math.round(run.latency_ms / 1000) })}
            {' · '}
            {t('{{count}} output tokens', { count: run.completion_tokens })}
            {' · '}¥{(run.quota / QUOTA_PER_YUAN).toFixed(2)}
          </p>
        )}

        {!props.compact && run && hasFigures && (
          <dl className='grid grid-cols-3 gap-2 text-xs tabular-nums'>
            <div className='flex flex-col gap-0.5'>
              <dt className='text-muted-foreground'>{t('Duration')}</dt>
              <dd className='text-foreground text-sm font-medium'>
                {t('{{seconds}}s', {
                  seconds: Math.round(run.latency_ms / 1000),
                })}
              </dd>
            </div>
            <div className='flex flex-col gap-0.5'>
              <dt className='text-muted-foreground'>{t('Tokens in / out')}</dt>
              <dd className='text-foreground text-sm font-medium'>
                {formatNumber(run.prompt_tokens, locale)} /{' '}
                {formatNumber(run.completion_tokens, locale)}
              </dd>
            </div>
            <div className='flex flex-col gap-0.5'>
              <dt className='text-muted-foreground'>{t('Cost')}</dt>
              <dd className='text-foreground text-sm font-medium'>
                ¥{(run.quota / QUOTA_PER_YUAN).toFixed(2)}
                {run.attempts > 1 && (
                  <span className='text-muted-foreground ms-1 text-xs font-normal'>
                    {t('{{count}} tries', { count: run.attempts })}
                  </span>
                )}
              </dd>
            </div>
          </dl>
        )}

        {finishedLabel && (
          <p className='text-muted-foreground text-xs tabular-nums'>
            {t('Result from {{time}}', { time: finishedLabel })}
            {pickedRun && (
              <button
                type='button'
                className='text-primary ms-2 underline-offset-2 hover:underline'
                onClick={() => setPicked(null)}
              >
                {t('Back to latest')}
              </button>
            )}
          </p>
        )}

        <div className='flex items-end gap-3'>
          <div className='min-w-0 flex-1'>
            <HourStrip
              hourly={props.result.hourly}
              runs={props.result.hourlyRuns}
              selectedRunId={pickedRun?.id}
              onSelect={(item) => setPicked(item.id)}
            />
          </div>
          {source && (
            <Button
              variant='ghost'
              size='icon-sm'
              aria-label={t('View source')}
              title={t('View source')}
              onClick={() => props.onViewSource(target.model, source)}
            >
              <CodeXml aria-hidden='true' />
            </Button>
          )}
        </div>
      </div>
    </article>
  )
}

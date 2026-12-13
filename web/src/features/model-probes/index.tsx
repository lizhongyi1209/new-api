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
import { Pencil, Play } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'

import { ProbeCard } from './components/probe-card'
import { ProbeEditorDrawer } from './components/probe-editor-drawer'
import { SAMPLE_PROBES, SAMPLE_RUNS } from './lib/sample-data'
import { nextProbeRunAt } from './lib/schedule'
import type { ProbeRun } from './types'

function formatCountdown(milliseconds: number): string {
  const totalSeconds = Math.max(0, Math.floor(milliseconds / 1000))
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  const pad = (value: number) => String(value).padStart(2, '0')
  return hours > 0
    ? `${hours}:${pad(minutes)}:${pad(seconds)}`
    : `${pad(minutes)}:${pad(seconds)}`
}

/** Admin page that replays each model's latest probe output. */
export function ModelProbes() {
  const { t } = useTranslation()
  const [probeId, setProbeId] = useState(SAMPLE_PROBES[0].id)
  const [editing, setEditing] = useState(false)
  const [source, setSource] = useState<{ run: ProbeRun; html: string } | null>(
    null
  )
  const [now, setNow] = useState(() => new Date())

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000)
    return () => window.clearInterval(timer)
  }, [])

  const probe =
    SAMPLE_PROBES.find((item) => item.id === probeId) ?? SAMPLE_PROBES[0]
  const nextRun = nextProbeRunAt(now, probe.schedule)
  const nextRunClock = `${String(nextRun.getHours()).padStart(2, '0')}:${String(nextRun.getMinutes()).padStart(2, '0')}`

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Model probes')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button variant='outline' onClick={() => setEditing(true)}>
          <Pencil aria-hidden='true' />
          {t('Edit')}
        </Button>
        <Button onClick={() => toast.info(t('Preview only, nothing was run'))}>
          <Play aria-hidden='true' />
          {t('Run now')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-5'>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <NativeSelect
              aria-label={t('Probe')}
              className='w-full sm:w-72'
              value={String(probe.id)}
              onChange={(event) => setProbeId(Number(event.target.value))}
            >
              {SAMPLE_PROBES.map((item) => (
                <NativeSelectOption key={item.id} value={String(item.id)}>
                  {t(item.name)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <p className='text-muted-foreground text-sm tabular-nums'>
              {t('Next run')}{' '}
              <span className='text-foreground font-medium'>
                {nextRunClock}
              </span>
              <span className='mx-2 opacity-40'>·</span>
              {t('in {{time}}', {
                time: formatCountdown(nextRun.getTime() - now.getTime()),
              })}
            </p>
          </div>

          <div className='grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3'>
            {SAMPLE_RUNS.map((run) => (
              <ProbeCard
                key={run.id}
                run={run}
                onViewSource={(item, html) => setSource({ run: item, html })}
              />
            ))}
          </div>
        </div>

        <ProbeEditorDrawer
          open={editing}
          onOpenChange={setEditing}
          probe={probe}
        />

        <Dialog
          open={source !== null}
          onOpenChange={(open) => !open && setSource(null)}
        >
          <DialogContent className='sm:max-w-4xl'>
            <DialogHeader>
              <DialogTitle className='font-mono'>
                {source?.run.target.model}
              </DialogTitle>
            </DialogHeader>
            <pre className='bg-muted max-h-[70dvh] overflow-auto rounded-lg p-4 font-mono text-xs leading-relaxed'>
              {source?.html}
            </pre>
          </DialogContent>
        </Dialog>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

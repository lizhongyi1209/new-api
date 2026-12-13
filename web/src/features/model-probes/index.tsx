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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Play, Plus, Radar } from 'lucide-react'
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
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import {
  SEGMENTED_SWITCH_CLASS,
  SEGMENTED_SWITCH_ITEM_CLASS,
} from '@/features/task-plugins/components/plugin-kind-switch'
import { handleServerError } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'

import { listModelProbeRuns, listModelProbes, runModelProbe } from './api'
import { ProbeCard } from './components/probe-card'
import { ProbeEditorDrawer } from './components/probe-editor-drawer'
import {
  GRID_SIZES,
  readGridSize,
  saveGridSize,
  type GridSize,
} from './lib/grid-size'
import { sortByLatestResult, summarizeTargets } from './lib/runs'

const NEW_PROBE_ID = 0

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
  const queryClient = useQueryClient()
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [source, setSource] = useState<{ title: string; text: string } | null>(
    null
  )
  const [now, setNow] = useState(() => new Date())
  const [gridSize, setGridSize] = useState<GridSize>(readGridSize)

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000)
    return () => window.clearInterval(timer)
  }, [])

  const probes = useQuery({
    queryKey: ['model-probes', 'list'],
    queryFn: listModelProbes,
    refetchInterval: 30_000,
  })
  const probeList = probes.data ?? []
  const probe = probeList.find((item) => item.id === selectedId) ?? probeList[0]

  const runs = useQuery({
    queryKey: ['model-probes', 'runs', probe?.id],
    queryFn: () => listModelProbeRuns(probe?.id ?? 0),
    enabled: Boolean(probe),
    refetchInterval: (query) =>
      query.state.data?.some((run) => run.status === 'running')
        ? 5_000
        : 30_000,
  })

  const runNow = useMutation({
    mutationFn: () => runModelProbe(probe?.id ?? 0),
    onSuccess: () => {
      toast.success(t('Probe started'))
      void queryClient.invalidateQueries({ queryKey: ['model-probes'] })
    },
    onError: (error) => handleServerError(error),
  })

  const results = probe
    ? sortByLatestResult(summarizeTargets(probe.targets, runs.data ?? [], now))
    : []
  const grid =
    GRID_SIZES.find((size) => size.value === gridSize) ?? GRID_SIZES[1]
  const compact = gridSize === 'small' || gridSize === 'mini'
  const nextRun = probe?.next_run_at ? new Date(probe.next_run_at * 1000) : null
  const editingProbe = probeList.find((item) => item.id === editingId)

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Model probes')}</SectionPageLayout.Title>
      {probe && (
        <SectionPageLayout.Actions>
          <Button variant='outline' onClick={() => setEditingId(probe.id)}>
            <Pencil aria-hidden='true' />
            {t('Edit')}
          </Button>
          <Button disabled={runNow.isPending} onClick={() => runNow.mutate()}>
            <Play aria-hidden='true' />
            {t('Run now')}
          </Button>
        </SectionPageLayout.Actions>
      )}
      <SectionPageLayout.Content>
        {!probe && (
          <Empty className='min-h-72 border'>
            <EmptyHeader>
              <EmptyMedia variant='icon'>
                <Radar />
              </EmptyMedia>
              <EmptyTitle>
                {probes.isLoading ? t('Loading…') : t('No probes yet')}
              </EmptyTitle>
              <EmptyDescription>
                {t(
                  'Send one prompt to the models you choose on a schedule and replay what each one generates.'
                )}
              </EmptyDescription>
            </EmptyHeader>
            {!probes.isLoading && (
              <EmptyContent>
                <Button onClick={() => setEditingId(NEW_PROBE_ID)}>
                  <Plus aria-hidden='true' />
                  {t('New probe')}
                </Button>
              </EmptyContent>
            )}
          </Empty>
        )}

        {probe && (
          <div className='flex flex-col gap-5'>
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <NativeSelect
                aria-label={t('Probe')}
                className='w-full sm:w-72'
                value={String(probe.id)}
                onChange={(event) => {
                  const value = Number(event.target.value)
                  if (value === NEW_PROBE_ID) {
                    setEditingId(NEW_PROBE_ID)
                    return
                  }
                  setSelectedId(value)
                }}
              >
                {probeList.map((item) => (
                  <NativeSelectOption key={item.id} value={String(item.id)}>
                    {item.name}
                  </NativeSelectOption>
                ))}
                <NativeSelectOption value={String(NEW_PROBE_ID)}>
                  {t('+ New probe')}
                </NativeSelectOption>
              </NativeSelect>
              <div className='flex flex-wrap items-center gap-4'>
                <p className='text-muted-foreground text-sm tabular-nums'>
                  {probe.running && (
                    <span className='text-foreground font-medium'>
                      {t('Running now')}
                      {nextRun && <span className='mx-2 opacity-40'>·</span>}
                    </span>
                  )}
                  {nextRun && (
                    <>
                      {t('Next run')}{' '}
                      <span className='text-foreground font-medium'>
                        {`${String(nextRun.getHours()).padStart(2, '0')}:${String(nextRun.getMinutes()).padStart(2, '0')}`}
                      </span>
                      <span className='mx-2 opacity-40'>·</span>
                      {t('in {{time}}', {
                        time: formatCountdown(
                          nextRun.getTime() - now.getTime()
                        ),
                      })}
                    </>
                  )}
                </p>
                <ToggleGroup
                  value={[gridSize]}
                  onValueChange={(values) => {
                    const next = values.find((value) => value !== gridSize) as
                      | GridSize
                      | undefined
                    if (!next) return
                    setGridSize(next)
                    saveGridSize(next)
                  }}
                  aria-label={t('Card size')}
                  spacing={1}
                  className={SEGMENTED_SWITCH_CLASS}
                >
                  {GRID_SIZES.map((size) => (
                    <ToggleGroupItem
                      key={size.value}
                      value={size.value}
                      className={SEGMENTED_SWITCH_ITEM_CLASS}
                    >
                      {t(size.label)}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
              </div>
            </div>

            <div className={cn('grid gap-4', grid.className)}>
              {results.map((result) => (
                <ProbeCard
                  key={result.target.id}
                  result={result}
                  compact={compact}
                  onViewSource={(title, text) => setSource({ title, text })}
                />
              ))}
            </div>
          </div>
        )}

        {editingId !== null && (
          <ProbeEditorDrawer
            key={editingId}
            open
            onOpenChange={(open) => !open && setEditingId(null)}
            probe={editingProbe}
            onSaved={(saved) => setSelectedId(saved.id)}
          />
        )}

        <Dialog
          open={source !== null}
          onOpenChange={(open) => !open && setSource(null)}
        >
          <DialogContent className='sm:max-w-4xl'>
            <DialogHeader>
              <DialogTitle className='font-mono'>{source?.title}</DialogTitle>
            </DialogHeader>
            <pre className='bg-muted max-h-[70dvh] overflow-auto rounded-lg p-4 font-mono text-xs leading-relaxed'>
              {source?.text}
            </pre>
          </DialogContent>
        </Dialog>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

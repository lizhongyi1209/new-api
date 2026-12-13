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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'

import { createModelProbe, updateModelProbe } from '../api'
import type { ModelProbe, ModelProbeInput } from '../types'
import { ProbeTargetList } from './probe-target-list'

const INTERVAL_OPTIONS = [30, 60, 120, 180, 360]

const NEW_PROBE: ModelProbeInput = {
  name: '',
  prompt: '',
  targets: [],
  interval_minutes: 60,
  window_start: '08:00',
  window_end: '00:00',
  concurrency: 4,
  timeout_seconds: 600,
  max_retries: 1,
  retention_days: 1,
}

type ProbeEditorDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The probe to edit; absent to create one. */
  probe?: ModelProbe
  onSaved: (probe: ModelProbe) => void
}

/** Create or edit a probe. Mount with a key per probe so the form resets. */
export function ProbeEditorDrawer(props: ProbeEditorDrawerProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [form, setForm] = useState<ModelProbeInput>(() => {
    if (!props.probe) return NEW_PROBE
    return {
      name: props.probe.name,
      prompt: props.probe.prompt,
      targets: props.probe.targets,
      interval_minutes: props.probe.interval_minutes,
      window_start: props.probe.window_start,
      window_end: props.probe.window_end,
      concurrency: props.probe.concurrency,
      timeout_seconds: props.probe.timeout_seconds,
      max_retries: props.probe.max_retries,
      retention_days: props.probe.retention_days,
    }
  })
  const set = (patch: Partial<ModelProbeInput>) =>
    setForm((current) => ({ ...current, ...patch }))
  const setNumber =
    (field: keyof ModelProbeInput) =>
    (event: React.ChangeEvent<HTMLInputElement>) =>
      set({ [field]: Number(event.target.value) })

  const save = useMutation({
    mutationFn: () =>
      props.probe
        ? updateModelProbe(props.probe.id, form)
        : createModelProbe(form),
    onSuccess: (probe) => {
      toast.success(t('Saved'))
      void queryClient.invalidateQueries({ queryKey: ['model-probes'] })
      props.onSaved(probe)
      props.onOpenChange(false)
    },
    onError: (error) => handleServerError(error),
  })

  return (
    <Sheet open={props.open} onOpenChange={props.onOpenChange}>
      <SheetContent className={sideDrawerContentClassName('sm:max-w-xl')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>
            {props.probe ? t('Edit probe') : t('New probe')}
          </SheetTitle>
        </SheetHeader>

        <form
          id='model-probe-form'
          className={sideDrawerFormClassName()}
          onSubmit={(event) => {
            event.preventDefault()
            save.mutate()
          }}
        >
          <SideDrawerSection>
            <div className='flex flex-col gap-2'>
              <Label htmlFor='probe-name'>{t('Name')}</Label>
              <Input
                id='probe-name'
                required
                maxLength={128}
                value={form.name}
                onChange={(event) => set({ name: event.target.value })}
              />
            </div>
            <div className='flex flex-col gap-2'>
              <Label htmlFor='probe-prompt'>{t('Probe prompt')}</Label>
              <Textarea
                id='probe-prompt'
                required
                rows={5}
                value={form.prompt}
                onChange={(event) => set({ prompt: event.target.value })}
              />
            </div>
          </SideDrawerSection>

          <SideDrawerSection>
            <div className='flex items-baseline justify-between gap-2'>
              <h3 className='text-sm font-semibold'>{t('Models to test')}</h3>
              <span className='text-muted-foreground text-xs'>
                {t('{{count}} selected', { count: form.targets.length })}
              </span>
            </div>
            <ProbeTargetList
              targets={form.targets}
              onChange={(targets) => set({ targets })}
            />
          </SideDrawerSection>

          <SideDrawerSection>
            <h3 className='text-sm font-semibold'>{t('Schedule')}</h3>
            <div className='grid grid-cols-1 gap-4 sm:grid-cols-3'>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-interval'>{t('Every')}</Label>
                <NativeSelect
                  id='probe-interval'
                  className='w-full'
                  value={String(form.interval_minutes)}
                  onChange={(event) =>
                    set({ interval_minutes: Number(event.target.value) })
                  }
                >
                  {INTERVAL_OPTIONS.map((minutes) => (
                    <NativeSelectOption key={minutes} value={String(minutes)}>
                      {minutes < 60
                        ? t('{{count}} minutes', { count: minutes })
                        : t('{{count}} hours', { count: minutes / 60 })}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-window-start'>{t('Start time')}</Label>
                <Input
                  id='probe-window-start'
                  type='time'
                  required
                  value={form.window_start}
                  onChange={(event) =>
                    set({ window_start: event.target.value })
                  }
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-window-end'>{t('End time')}</Label>
                <Input
                  id='probe-window-end'
                  type='time'
                  required
                  value={form.window_end}
                  onChange={(event) => set({ window_end: event.target.value })}
                />
              </div>
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Runs at {{start}} and then every {{interval}} minutes until {{end}}. 00:00 means midnight.',
                {
                  start: form.window_start,
                  interval: form.interval_minutes,
                  end: form.window_end,
                }
              )}
            </p>
          </SideDrawerSection>

          <SideDrawerSection>
            <h3 className='text-sm font-semibold'>{t('Limits')}</h3>
            <div className='grid grid-cols-2 gap-4'>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-concurrency'>{t('Concurrency')}</Label>
                <Input
                  id='probe-concurrency'
                  type='number'
                  min={1}
                  max={16}
                  required
                  value={form.concurrency}
                  onChange={setNumber('concurrency')}
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-timeout'>{t('Timeout (seconds)')}</Label>
                <Input
                  id='probe-timeout'
                  type='number'
                  min={60}
                  max={1800}
                  required
                  value={form.timeout_seconds}
                  onChange={setNumber('timeout_seconds')}
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-retries'>{t('Retries')}</Label>
                <Input
                  id='probe-retries'
                  type='number'
                  min={0}
                  max={3}
                  required
                  value={form.max_retries}
                  onChange={setNumber('max_retries')}
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-retention'>
                  {t('Keep results (days)')}
                </Label>
                <Input
                  id='probe-retention'
                  type='number'
                  min={1}
                  max={90}
                  required
                  value={form.retention_days}
                  onChange={setNumber('retention_days')}
                />
              </div>
            </div>
          </SideDrawerSection>
        </form>

        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose render={<Button type='button' variant='outline' />}>
            {t('Cancel')}
          </SheetClose>
          <Button
            type='submit'
            form='model-probe-form'
            disabled={save.isPending || form.targets.length === 0}
          >
            {save.isPending ? t('Saving...') : t('Save changes')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

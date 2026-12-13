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
import { toast } from 'sonner'

import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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

import { SAMPLE_MODELS } from '../lib/sample-data'
import type { ModelProbe } from '../types'

const INTERVAL_OPTIONS = [30, 60, 120, 180, 360]
const CHANNEL_OPTIONS = [533, 568]

type ProbeEditorDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  probe: ModelProbe
}

export function ProbeEditorDrawer(props: ProbeEditorDrawerProps) {
  const { t } = useTranslation()
  const [interval, setIntervalMinutes] = useState(
    props.probe.schedule.intervalMinutes
  )
  const [windowStart, setWindowStart] = useState(
    props.probe.schedule.windowStart
  )
  const [windowEnd, setWindowEnd] = useState(props.probe.schedule.windowEnd)

  // Pinned targets first (a model may appear once per channel), then the
  // models that are not probed yet.
  const targetedModels = new Set(
    props.probe.targets.map((target) => target.model)
  )
  const rows = [
    ...props.probe.targets.map((target) => ({ ...target, checked: true })),
    ...SAMPLE_MODELS.filter((model) => !targetedModels.has(model)).map(
      (model) => ({ model, channelId: null, checked: false })
    ),
  ]

  return (
    <Sheet open={props.open} onOpenChange={props.onOpenChange}>
      <SheetContent className={sideDrawerContentClassName('sm:max-w-xl')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>{t('Edit probe')}</SheetTitle>
        </SheetHeader>

        <form
          id='model-probe-form'
          className={sideDrawerFormClassName()}
          onSubmit={(event) => {
            event.preventDefault()
            toast.info(t('Preview only, nothing was saved'))
            props.onOpenChange(false)
          }}
        >
          <SideDrawerSection>
            <div className='flex flex-col gap-2'>
              <Label htmlFor='probe-name'>{t('Name')}</Label>
              <Input id='probe-name' defaultValue={t(props.probe.name)} />
            </div>
            <div className='flex flex-col gap-2'>
              <Label htmlFor='probe-prompt'>{t('Probe prompt')}</Label>
              <Textarea
                id='probe-prompt'
                rows={5}
                defaultValue={props.probe.prompt}
              />
            </div>
          </SideDrawerSection>

          <SideDrawerSection>
            <h3 className='text-sm font-semibold'>{t('Schedule')}</h3>
            <div className='grid grid-cols-1 gap-4 sm:grid-cols-3'>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-interval'>{t('Every')}</Label>
                <NativeSelect
                  id='probe-interval'
                  className='w-full'
                  value={String(interval)}
                  onChange={(event) =>
                    setIntervalMinutes(Number(event.target.value))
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
                  value={windowStart}
                  onChange={(event) => setWindowStart(event.target.value)}
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-window-end'>{t('End time')}</Label>
                <Input
                  id='probe-window-end'
                  type='time'
                  value={windowEnd}
                  onChange={(event) => setWindowEnd(event.target.value)}
                />
              </div>
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Runs at {{start}} and then every {{interval}} minutes until {{end}}. 00:00 means midnight.',
                {
                  start: windowStart,
                  interval,
                  end: windowEnd,
                }
              )}
            </p>
          </SideDrawerSection>

          <SideDrawerSection>
            <h3 className='text-sm font-semibold'>{t('Models')}</h3>
            <ul className='flex flex-col divide-y rounded-lg border'>
              {rows.map((row) => {
                const model = row.model
                const channel = row.channelId
                const checkboxId = `probe-model-${model}-${channel ?? 'auto'}`
                return (
                  <li
                    key={checkboxId}
                    className='flex items-center gap-3 px-3 py-2'
                  >
                    <Checkbox id={checkboxId} defaultChecked={row.checked} />
                    <Label
                      htmlFor={checkboxId}
                      className='flex-1 font-mono font-normal'
                    >
                      {model}
                    </Label>
                    <NativeSelect
                      size='sm'
                      aria-label={t('Channel for {{model}}', { model })}
                      defaultValue={channel ? String(channel) : 'auto'}
                    >
                      <NativeSelectOption value='auto'>
                        {t('Auto routing')}
                      </NativeSelectOption>
                      {CHANNEL_OPTIONS.map((id) => (
                        <NativeSelectOption key={id} value={String(id)}>
                          #{id}
                        </NativeSelectOption>
                      ))}
                    </NativeSelect>
                  </li>
                )
              })}
            </ul>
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
                  defaultValue={props.probe.concurrency}
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-timeout'>{t('Timeout (seconds)')}</Label>
                <Input
                  id='probe-timeout'
                  type='number'
                  min={60}
                  max={1800}
                  defaultValue={props.probe.timeoutSeconds}
                />
              </div>
              <div className='flex flex-col gap-2'>
                <Label htmlFor='probe-retries'>{t('Retries')}</Label>
                <Input
                  id='probe-retries'
                  type='number'
                  min={0}
                  max={3}
                  defaultValue={props.probe.maxRetries}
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
                  defaultValue={props.probe.retentionDays}
                />
              </div>
            </div>
          </SideDrawerSection>
        </form>

        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose render={<Button type='button' variant='outline' />}>
            {t('Cancel')}
          </SheetClose>
          <Button type='submit' form='model-probe-form'>
            {t('Save changes')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

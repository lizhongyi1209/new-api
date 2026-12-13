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
import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { getEnabledModels, searchChannels } from '@/features/channels/api'

import {
  API_FORMAT_OPTIONS,
  REASONING_EFFORT_OPTIONS,
} from '../lib/reasoning-effort'
import type { ApiFormat, ProbeTarget, ReasoningEffort } from '../types'

const AUTO_ROUTING = 'auto'
const MODEL_DEFAULT = 'default'
const AUTO_FORMAT = 'auto'

type ProbeTargetListProps = {
  targets: ProbeTarget[]
  onChange: (targets: ProbeTarget[]) => void
}

/** Editable probe targets: search to add a model, then pick its channel and reasoning effort. */
export function ProbeTargetList(props: ProbeTargetListProps) {
  const { t } = useTranslation()
  const models = useQuery({
    queryKey: ['model-probes', 'enabled-models'],
    queryFn: async () => (await getEnabledModels()).data ?? [],
    staleTime: 60_000,
  })

  const update = (index: number, patch: Partial<ProbeTarget>) =>
    props.onChange(
      props.targets.map((target, position) =>
        position === index ? { ...target, ...patch } : target
      )
    )

  return (
    <div className='flex flex-col gap-3'>
      {props.targets.length > 0 && (
        <ul className='flex flex-col divide-y rounded-lg border'>
          {props.targets.map((target, index) => (
            <ProbeTargetRow
              key={target.id}
              target={target}
              onChange={(patch) => update(index, patch)}
              onRemove={() =>
                props.onChange(
                  props.targets.filter(
                    (_target, position) => position !== index
                  )
                )
              }
            />
          ))}
        </ul>
      )}
      <Combobox
        aria-label={t('Add a model')}
        options={(models.data ?? []).map((model) => ({
          value: model,
          label: model,
        }))}
        value={null}
        onValueChange={(model: string | null) => {
          if (!model) return
          props.onChange([
            ...props.targets,
            {
              id: crypto.randomUUID(),
              model,
              channel_id: null,
              reasoning_effort: '',
              api_format: '',
            },
          ])
        }}
        placeholder={t('Add a model')}
        searchPlaceholder={t('Type a keyword to search models')}
        emptyText={models.isLoading ? t('Loading…') : t('No matching models')}
      />
    </div>
  )
}

type ProbeTargetRowProps = {
  target: ProbeTarget
  onChange: (patch: Partial<ProbeTarget>) => void
  onRemove: () => void
}

function ProbeTargetRow(props: ProbeTargetRowProps) {
  const { t } = useTranslation()
  const model = props.target.model
  const channels = useQuery({
    queryKey: ['model-probes', 'channels-for-model', model],
    queryFn: async () => {
      const response = await searchChannels({ model, page_size: 100 })
      // The search matches model names by substring; keep exact matches only.
      return (response.data?.items ?? []).filter((channel) =>
        String(channel.models ?? '')
          .split(',')
          .map((name) => name.trim())
          .includes(model)
      )
    },
    staleTime: 60_000,
  })

  return (
    <li className='flex flex-col gap-2 px-3 py-2.5'>
      <div className='flex items-center gap-2'>
        <span className='min-w-0 flex-1 truncate font-mono text-sm'>
          {model}
        </span>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          aria-label={t('Remove {{model}}', { model })}
          onClick={props.onRemove}
        >
          <X aria-hidden='true' />
        </Button>
      </div>
      <div className='grid grid-cols-1 gap-2 sm:grid-cols-2'>
        <NativeSelect
          size='sm'
          className='w-full sm:col-span-2'
          aria-label={t('Channel for {{model}}', { model })}
          value={
            props.target.channel_id === null
              ? AUTO_ROUTING
              : String(props.target.channel_id)
          }
          onChange={(event) =>
            props.onChange({
              channel_id:
                event.target.value === AUTO_ROUTING
                  ? null
                  : Number(event.target.value),
            })
          }
        >
          <NativeSelectOption value={AUTO_ROUTING}>
            {t('Auto routing')}
          </NativeSelectOption>
          {(channels.data ?? []).map((channel) => (
            <NativeSelectOption key={channel.id} value={String(channel.id)}>
              {`#${channel.id} · ${channel.name}`}
              {channel.status === 1 ? '' : ` (${t('Disabled')})`}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect
          size='sm'
          className='w-full'
          aria-label={t('Reasoning effort for {{model}}', { model })}
          value={props.target.reasoning_effort || MODEL_DEFAULT}
          onChange={(event) =>
            props.onChange({
              reasoning_effort:
                event.target.value === MODEL_DEFAULT
                  ? ''
                  : (event.target.value as ReasoningEffort),
            })
          }
        >
          {REASONING_EFFORT_OPTIONS.map((option) => (
            <NativeSelectOption
              key={option.value || MODEL_DEFAULT}
              value={option.value || MODEL_DEFAULT}
            >
              {t('Reasoning: {{level}}', { level: t(option.label) })}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect
          size='sm'
          className='w-full'
          aria-label={t('Interface format for {{model}}', { model })}
          value={props.target.api_format || AUTO_FORMAT}
          onChange={(event) =>
            props.onChange({
              api_format:
                event.target.value === AUTO_FORMAT
                  ? ''
                  : (event.target.value as ApiFormat),
            })
          }
        >
          {API_FORMAT_OPTIONS.map((option) => (
            <NativeSelectOption
              key={option.value || AUTO_FORMAT}
              value={option.value || AUTO_FORMAT}
            >
              {t('Interface: {{format}}', { format: t(option.label) })}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </div>
    </li>
  )
}

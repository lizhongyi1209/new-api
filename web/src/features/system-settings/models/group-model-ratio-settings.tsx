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
import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StaticDataTable } from '@/components/data-table'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getEnabledModels } from '@/features/channels/api'

import { useUpdateOption } from '../hooks/use-update-option'
import {
  MAX_GROUP_MODEL_RATIO,
  type GroupModelRatioRow,
  type GroupModelRatioRowError,
  parseGroupModelRatios,
  previewGroupModelRules,
  ratiosToRows,
  rowsToRatios,
  validateGroupModelRatioRow,
} from './group-model-ratio'

const PREVIEW_LIMIT = 4

type GroupModelRatioSettingsProps = {
  defaultValue: string
  groupRatio: string
}

export function GroupModelRatioSettings(props: GroupModelRatioSettingsProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [rows, setRows] = useState<GroupModelRatioRow[]>([])
  const [nextId, setNextId] = useState(1)

  useEffect(() => {
    const initial = ratiosToRows(parseGroupModelRatios(props.defaultValue))
    setRows(initial)
    setNextId(initial.length + 1)
  }, [props.defaultValue])

  const groupRatios = useMemo(() => {
    try {
      const parsed = JSON.parse(props.groupRatio || '{}') as unknown
      return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
        ? (parsed as Record<string, number>)
        : {}
    } catch {
      return {}
    }
  }, [props.groupRatio])
  const groupNames = useMemo(
    () => Object.keys(groupRatios).sort(),
    [groupRatios]
  )

  const enabledModels = useQuery({
    queryKey: ['channel-models-enabled'],
    queryFn: getEnabledModels,
    staleTime: 60_000,
  })
  const models = useMemo(
    () => enabledModels.data?.data ?? [],
    [enabledModels.data]
  )

  const errors = useMemo(() => {
    const map = new Map<number, GroupModelRatioRowError>()
    for (const row of rows) {
      map.set(row.id, validateGroupModelRatioRow(row, rows))
    }
    return map
  }, [rows])
  const hasErrors = [...errors.values()].some(Boolean)

  const previews = useMemo(() => {
    const byGroup = new Map<string, Map<string, string[]>>()
    const patternsByGroup = new Map<string, string[]>()
    for (const row of rows) {
      const group = row.group.trim()
      const list = patternsByGroup.get(group) ?? []
      list.push(row.pattern.trim())
      patternsByGroup.set(group, list)
    }
    for (const [group, patterns] of patternsByGroup) {
      byGroup.set(group, previewGroupModelRules(patterns, models))
    }
    return byGroup
  }, [rows, models])

  const savedValue = useMemo(
    // Rows are sorted, so compare against the saved rules in the same order.
    () =>
      JSON.stringify(
        rowsToRatios(ratiosToRows(parseGroupModelRatios(props.defaultValue)))
      ),
    [props.defaultValue]
  )
  const currentValue = useMemo(() => rowsToRatios(rows), [rows])
  const isDirty = JSON.stringify(currentValue) !== savedValue

  const updateRow = (
    id: number,
    field: 'group' | 'pattern' | 'ratio',
    value: string
  ) => {
    setRows((prev) =>
      prev.map((row) => (row.id === id ? { ...row, [field]: value } : row))
    )
  }

  const addRow = () => {
    const lastGroup = rows.at(-1)?.group ?? ''
    setRows((prev) => [
      ...prev,
      { id: nextId, group: lastGroup, pattern: '', ratio: '' },
    ])
    setNextId((prev) => prev + 1)
  }

  const handleSave = async () => {
    if (hasErrors) {
      toast.error(t('Fix the highlighted rules before saving'))
      return
    }
    await updateOption.mutateAsync({
      key: 'GroupModelRatio',
      value: JSON.stringify(currentValue),
    })
  }

  const errorText = (error: GroupModelRatioRowError) => {
    switch (error) {
      case 'group':
        return t('Select a group')
      case 'pattern':
        return t('Enter a model name or a prefix ending with *')
      case 'duplicate':
        return t('This group already has a rule for this model')
      case 'ratio':
        return t('Ratio must be greater than 0 and at most {{max}}', {
          max: MAX_GROUP_MODEL_RATIO,
        })
      default:
        return null
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Per-model group ratios')}</CardTitle>
        <CardDescription>
          {t(
            "Set a ratio for individual models inside a group. It replaces the group's ratio for those models only."
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-4'>
        <Alert>
          <AlertDescription className='space-y-1 text-sm'>
            <div>
              {t(
                'Match by the model name the customer requests. An exact name wins over a prefix; among prefixes, the longest wins.'
              )}
            </div>
            <div>
              {t(
                'Users with a special ratio for the group keep their proportion: model ratio × special ratio ÷ group ratio.'
              )}
            </div>
            <div>
              {t(
                'New requests use the change within 30 seconds; tasks already submitted keep their ratio.'
              )}
            </div>
          </AlertDescription>
        </Alert>

        <StaticDataTable
          data={rows}
          getRowKey={(row) => row.id}
          emptyClassName='text-muted-foreground py-8'
          emptyContent={t('No per-model group ratios configured')}
          columns={[
            {
              id: 'group',
              header: t('Group'),
              className: 'w-[200px]',
              cell: (row) => (
                <Select
                  items={groupNames.map((name) => ({
                    value: name,
                    label: name,
                  }))}
                  value={row.group || null}
                  onValueChange={(value) =>
                    updateRow(row.id, 'group', String(value ?? ''))
                  }
                >
                  <SelectTrigger
                    className='w-full min-w-0'
                    aria-label={t('Group')}
                    aria-invalid={errors.get(row.id) === 'group'}
                  >
                    <SelectValue placeholder={t('Select a group')} />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    {groupNames.map((name) => (
                      <SelectItem key={name} value={name}>
                        {name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ),
            },
            {
              id: 'pattern',
              header: t('Model or prefix*'),
              className: 'min-w-[280px]',
              cell: (row) => {
                const error = errors.get(row.id)
                const invalid = error === 'pattern' || error === 'duplicate'
                return (
                  <Field data-invalid={invalid}>
                    <Input
                      value={row.pattern}
                      placeholder='doubao-seedance-2-0-fast*'
                      aria-label={t('Model or prefix*')}
                      aria-invalid={invalid}
                      onChange={(e) =>
                        updateRow(row.id, 'pattern', e.target.value)
                      }
                    />
                    {invalid ? (
                      <FieldError>{errorText(error)}</FieldError>
                    ) : null}
                  </Field>
                )
              },
            },
            {
              id: 'ratio',
              header: t('Ratio'),
              className: 'w-[150px]',
              cell: (row) => {
                const invalid = errors.get(row.id) === 'ratio'
                const groupRatio = groupRatios[row.group.trim()]
                return (
                  <Field data-invalid={invalid}>
                    <Input
                      type='number'
                      min={0}
                      step={0.01}
                      value={row.ratio}
                      aria-label={`${t('Ratio')}: ${row.pattern}`}
                      aria-invalid={invalid}
                      onChange={(e) =>
                        updateRow(row.id, 'ratio', e.target.value)
                      }
                    />
                    {typeof groupRatio === 'number' ? (
                      <span className='text-muted-foreground text-xs'>
                        {t('Group ratio')}: {groupRatio}
                      </span>
                    ) : null}
                    {invalid ? (
                      <FieldError>{errorText('ratio')}</FieldError>
                    ) : null}
                  </Field>
                )
              },
            },
            {
              id: 'matches',
              header: t('Matched models'),
              className: 'w-[32%]',
              cell: (row) => {
                const matched =
                  previews.get(row.group.trim())?.get(row.pattern.trim()) ?? []
                if (!row.pattern.trim() || enabledModels.isLoading) {
                  return <span className='text-muted-foreground'>—</span>
                }
                if (matched.length === 0) {
                  return (
                    <span className='text-xs text-amber-600'>
                      {t('No enabled model matches this rule')}
                    </span>
                  )
                }
                return (
                  <div className='text-xs' title={matched.join('\n')}>
                    <div className='font-medium'>
                      {t('{{count}} models', { count: matched.length })}
                    </div>
                    <div className='text-muted-foreground font-mono break-all'>
                      {matched.slice(0, PREVIEW_LIMIT).join(', ')}
                      {matched.length > PREVIEW_LIMIT ? ' …' : ''}
                    </div>
                  </div>
                )
              },
            },
            {
              id: 'actions',
              header: t('Actions'),
              className: 'w-[72px] text-right',
              cellClassName: 'text-right',
              cell: (row) => (
                <Button
                  variant='ghost'
                  size='icon'
                  aria-label={t('Delete')}
                  onClick={() =>
                    setRows((prev) => prev.filter((item) => item.id !== row.id))
                  }
                >
                  <Trash2 className='text-destructive h-4 w-4' />
                </Button>
              ),
            },
          ]}
        />

        <div className='flex flex-wrap items-center justify-between gap-2'>
          <Button variant='outline' size='sm' onClick={addRow}>
            <Plus className='mr-2 h-4 w-4' />
            {t('Add rule')}
          </Button>
          <Button
            size='sm'
            onClick={handleSave}
            disabled={!isDirty || updateOption.isPending}
          >
            {updateOption.isPending
              ? t('Saving...')
              : t('Save per-model group ratios')}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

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
import {
  ChevronDown,
  Layers,
  Plus,
  Search,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'

import { useUpdateOption } from '../hooks/use-update-option'
import {
  diffGroupModelRatios,
  type GroupModelRatioRow,
  isValidGroupModelPattern,
  isValidGroupModelRatio,
  MAX_GROUP_MODEL_RATIO,
  matchGroupModelRule,
  parseGroupModelRatios,
  ratiosToRows,
  rowsToRatios,
} from './group-model-ratio'

type GroupModelRatioSettingsProps = {
  defaultValue: string
  groupRatio: string
}

async function getGroupModels(): Promise<Record<string, string[]>> {
  const res = await api.get('/api/group/models')
  return res.data?.data ?? {}
}

function formatRatio(value: number): string {
  return String(Math.round(value * 10000) / 10000)
}

export function GroupModelRatioSettings(props: GroupModelRatioSettingsProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [rows, setRows] = useState<GroupModelRatioRow[]>([])
  const [emptyGroups, setEmptyGroups] = useState<string[]>([])
  const [nextId, setNextId] = useState(1)
  const [groupToAdd, setGroupToAdd] = useState<string | null>(null)
  const [pickerGroup, setPickerGroup] = useState<string | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)

  const savedRatios = useMemo(
    () => parseGroupModelRatios(props.defaultValue),
    [props.defaultValue]
  )

  useEffect(() => {
    const initial = ratiosToRows(savedRatios)
    setRows(initial)
    setEmptyGroups([])
    setNextId(initial.length + 1)
  }, [savedRatios])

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

  const groupModels = useQuery({
    queryKey: ['group-models'],
    queryFn: getGroupModels,
    staleTime: 60_000,
  })

  const groups = useMemo(() => {
    const ordered: string[] = []
    for (const row of rows) {
      if (!ordered.includes(row.group)) ordered.push(row.group)
    }
    for (const group of emptyGroups) {
      if (!ordered.includes(group)) ordered.push(group)
    }
    return ordered
  }, [rows, emptyGroups])

  const addableGroups = Object.keys(groupRatios)
    .filter((group) => !groups.includes(group))
    .sort()

  const currentRatios = useMemo(() => rowsToRatios(rows), [rows])
  const diff = useMemo(
    () => diffGroupModelRatios(savedRatios, currentRatios),
    [savedRatios, currentRatios]
  )
  const changeCount =
    diff.added.length + diff.changed.length + diff.removed.length
  const invalidRows = rows.filter(
    (row) =>
      !isValidGroupModelRatio(row.ratio) ||
      !isValidGroupModelPattern(row.pattern)
  )

  const addGroup = () => {
    if (!groupToAdd) return
    setEmptyGroups((prev) => [...prev, groupToAdd])
    setGroupToAdd(null)
    setPickerGroup(groupToAdd)
  }

  const removeGroup = (group: string) => {
    setRows((prev) => prev.filter((row) => row.group !== group))
    setEmptyGroups((prev) => prev.filter((item) => item !== group))
  }

  const addRules = (group: string, patterns: string[], ratio: string) => {
    let id = nextId
    const added = patterns.map((pattern) => ({
      id: id++,
      group,
      pattern,
      ratio,
    }))
    setRows((prev) => [
      ...prev.filter(
        (row) => !(row.group === group && patterns.includes(row.pattern))
      ),
      ...added,
    ])
    setNextId(id)
  }

  const updateRatio = (id: number, ratio: string) => {
    setRows((prev) =>
      prev.map((row) => (row.id === id ? { ...row, ratio } : row))
    )
  }

  const removeRow = (id: number) => {
    setRows((prev) => {
      const row = prev.find((item) => item.id === id)
      const next = prev.filter((item) => item.id !== id)
      if (row && !next.some((item) => item.group === row.group)) {
        setEmptyGroups((groups) =>
          groups.includes(row.group) ? groups : [...groups, row.group]
        )
      }
      return next
    })
  }

  const requestSave = () => {
    if (invalidRows.length > 0) {
      toast.error(t('Fix the highlighted rules before saving'))
      return
    }
    setConfirmOpen(true)
  }

  const save = async () => {
    await updateOption.mutateAsync({
      key: 'GroupModelRatio',
      value: JSON.stringify(currentRatios),
    })
    setConfirmOpen(false)
  }

  return (
    <Card>
      <CardHeader className='gap-1.5'>
        <CardTitle className='flex items-center gap-2'>
          <Layers className='text-muted-foreground size-4' />
          {t('Per-model group ratios')}
        </CardTitle>
        <CardDescription className='max-w-3xl'>
          {t(
            "Set a ratio for individual models inside a group. It replaces the group's ratio for those models only."
          )}{' '}
          {t(
            'Users with a special ratio for the group keep their proportion: model ratio × special ratio ÷ group ratio.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className='flex flex-col gap-4'>
        <div className='bg-muted/40 flex flex-wrap items-center gap-2 rounded-lg border p-3'>
          <span className='text-sm font-medium'>{t('Add group')}</span>
          <Select
            items={addableGroups.map((name) => ({
              value: name,
              label: `${name} · ${formatRatio(groupRatios[name])}x`,
            }))}
            value={groupToAdd}
            onValueChange={(value) =>
              setGroupToAdd(value ? String(value) : null)
            }
          >
            <SelectTrigger
              className='w-full min-w-0 sm:w-72'
              aria-label={t('Add group')}
            >
              <SelectValue placeholder={t('Select a group')} />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              {addableGroups.map((name) => (
                <SelectItem key={name} value={name}>
                  {name} · {formatRatio(groupRatios[name])}x
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button size='sm' onClick={addGroup} disabled={!groupToAdd}>
            <Plus className='size-4' />
            {t('Add')}
          </Button>
        </div>

        {groups.length === 0 ? (
          <div className='text-muted-foreground flex flex-col items-center gap-1 rounded-lg border border-dashed px-4 py-10 text-center text-sm'>
            <span className='text-foreground font-medium'>
              {t('No per-model group ratios configured')}
            </span>
            <span>
              {t(
                'Add a group, then pick the models that should use their own ratio. Other models keep the group ratio.'
              )}
            </span>
          </div>
        ) : (
          <div className='flex flex-col gap-3'>
            {groups.map((group) => (
              <GroupNode
                key={group}
                group={group}
                defaultRatio={groupRatios[group]}
                rows={rows.filter((row) => row.group === group)}
                models={groupModels.data?.[group] ?? []}
                onPickModels={() => setPickerGroup(group)}
                onAddPrefix={(pattern, ratio) =>
                  addRules(group, [pattern], ratio)
                }
                onRatioChange={updateRatio}
                onRemoveRow={removeRow}
                onRemoveGroup={() => removeGroup(group)}
              />
            ))}
          </div>
        )}

        <div className='flex flex-wrap items-center justify-between gap-3 border-t pt-4'>
          <p className='text-muted-foreground text-sm'>
            {changeCount > 0
              ? t('{{count}} unsaved changes', { count: changeCount })
              : t(
                  'New requests use the change within 30 seconds; tasks already submitted keep their ratio.'
                )}
          </p>
          <Button
            onClick={requestSave}
            disabled={changeCount === 0 || updateOption.isPending}
          >
            {t('Review and save')}
          </Button>
        </div>
      </CardContent>

      {pickerGroup ? (
        <ModelPickerDialog
          group={pickerGroup}
          defaultRatio={groupRatios[pickerGroup]}
          models={groupModels.data?.[pickerGroup] ?? []}
          loading={groupModels.isLoading}
          configured={Object.fromEntries(
            rows
              .filter((row) => row.group === pickerGroup)
              .map((row) => [row.pattern, row.ratio])
          )}
          onClose={() => setPickerGroup(null)}
          onConfirm={(models, ratio) => {
            addRules(pickerGroup, models, ratio)
            setPickerGroup(null)
          }}
        />
      ) : null}

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t('Save per-model group ratios')}
        desc={t('These changes apply to new requests within 30 seconds.')}
        confirmText={t('Save')}
        isLoading={updateOption.isPending}
        handleConfirm={save}
      >
        <div className='flex max-h-72 flex-col gap-3 overflow-y-auto text-sm'>
          <ChangeList
            title={t('Added')}
            tone='text-emerald-600 dark:text-emerald-400'
            items={diff.added.map(
              (c) => `${c.group} · ${c.pattern} → ${formatRatio(c.after ?? 0)}x`
            )}
          />
          <ChangeList
            title={t('Changed')}
            tone='text-amber-600 dark:text-amber-400'
            items={diff.changed.map(
              (c) =>
                `${c.group} · ${c.pattern}: ${formatRatio(c.before ?? 0)}x → ${formatRatio(c.after ?? 0)}x`
            )}
          />
          <ChangeList
            title={t('Removed')}
            tone='text-destructive'
            items={diff.removed.map(
              (c) =>
                `${c.group} · ${c.pattern} (${formatRatio(c.before ?? 0)}x)`
            )}
          />
        </div>
      </ConfirmDialog>
    </Card>
  )
}

function ChangeList(props: { title: string; tone: string; items: string[] }) {
  if (props.items.length === 0) return null
  return (
    <div className='flex flex-col gap-1'>
      <div className={cn('text-xs font-semibold tracking-wide', props.tone)}>
        {props.title} · {props.items.length}
      </div>
      <ul className='flex flex-col gap-0.5 font-mono text-xs break-all'>
        {props.items.map((item) => (
          <li key={item}>{item}</li>
        ))}
      </ul>
    </div>
  )
}

type GroupNodeProps = {
  group: string
  defaultRatio: number | undefined
  rows: GroupModelRatioRow[]
  models: string[]
  onPickModels: () => void
  onAddPrefix: (pattern: string, ratio: string) => void
  onRatioChange: (id: number, ratio: string) => void
  onRemoveRow: (id: number) => void
  onRemoveGroup: () => void
}

function GroupNode(props: GroupNodeProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(true)
  const [prefixOpen, setPrefixOpen] = useState(false)
  const [prefix, setPrefix] = useState('')
  const [prefixRatio, setPrefixRatio] = useState('')
  const patterns = props.rows.map((row) => row.pattern)
  const prefixValid =
    prefix.trim().endsWith('*') && isValidGroupModelPattern(prefix)
  const prefixMatches = prefixValid
    ? props.models.filter((model) =>
        model.startsWith(prefix.trim().slice(0, -1))
      )
    : []
  let prefixHint = t(
    'A prefix covers every model whose name starts with it. An exact model name always wins over a prefix.'
  )
  if (prefix.trim() && !prefixValid) {
    prefixHint = t('A prefix rule must end with *')
  } else if (prefixValid && prefixMatches.length === 0) {
    prefixHint = t('No enabled model matches this rule')
  } else if (prefixValid) {
    prefixHint = t('Matches {{count}} models: {{models}}', {
      count: prefixMatches.length,
      models:
        prefixMatches.slice(0, 6).join(', ') +
        (prefixMatches.length > 6 ? ' …' : ''),
    })
  }

  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className='bg-card overflow-hidden rounded-xl border'
    >
      <div className='flex flex-wrap items-center gap-2 px-3 py-2.5 sm:px-4'>
        <CollapsibleTrigger
          render={
            <button
              type='button'
              className='hover:bg-muted -ml-1 flex min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1 text-left'
            />
          }
        >
          <ChevronDown
            className={cn(
              'text-muted-foreground size-4 shrink-0 transition-transform',
              !open && '-rotate-90'
            )}
          />
          <span className='truncate font-medium'>{props.group}</span>
          <Badge variant='secondary' className='tabular-nums'>
            {t('Group ratio')} {formatRatio(props.defaultRatio ?? 1)}x
          </Badge>
          <span className='text-muted-foreground text-xs'>
            {t('{{count}} models', { count: props.rows.length })}
          </span>
        </CollapsibleTrigger>
        <div className='flex items-center gap-1'>
          <Button size='sm' variant='outline' onClick={props.onPickModels}>
            <Plus className='size-4' />
            {t('Add models')}
          </Button>
          <Button
            size='icon'
            variant='ghost'
            aria-label={t('Remove group')}
            onClick={props.onRemoveGroup}
          >
            <Trash2 className='text-muted-foreground size-4' />
          </Button>
        </div>
      </div>
      <CollapsibleContent>
        <div className='border-t'>
          {props.rows.length === 0 ? (
            <p className='text-muted-foreground px-4 py-5 text-sm'>
              {t('No models in this group use their own ratio yet.')}
            </p>
          ) : (
            <ul className='divide-y'>
              {props.rows.map((row) => (
                <RuleRow
                  key={row.id}
                  row={row}
                  defaultRatio={props.defaultRatio}
                  matchCount={
                    row.pattern.endsWith('*')
                      ? props.models.filter(
                          (model) =>
                            matchGroupModelRule(patterns, model) === row.pattern
                        ).length
                      : null
                  }
                  onRatioChange={(ratio) => props.onRatioChange(row.id, ratio)}
                  onRemove={() => props.onRemoveRow(row.id)}
                />
              ))}
            </ul>
          )}
          <div className='bg-muted/30 border-t px-4 py-2'>
            <button
              type='button'
              className='text-muted-foreground hover:text-foreground flex items-center gap-1.5 text-xs'
              onClick={() => setPrefixOpen((value) => !value)}
              aria-expanded={prefixOpen}
            >
              <SlidersHorizontal className='size-3.5' />
              {t('Advanced: match by prefix')}
            </button>
            {prefixOpen ? (
              <div className='flex flex-col gap-2 py-2'>
                <div className='flex flex-wrap items-center gap-2'>
                  <Input
                    value={prefix}
                    onChange={(e) => setPrefix(e.target.value)}
                    placeholder='doubao-seedance-2-0-fast*'
                    aria-label={t('Model prefix')}
                    className='w-full min-w-0 font-mono sm:w-72'
                  />
                  <Input
                    type='number'
                    min={0}
                    step={0.01}
                    value={prefixRatio}
                    onChange={(e) => setPrefixRatio(e.target.value)}
                    placeholder={t('Ratio')}
                    aria-label={t('Ratio')}
                    className='w-28'
                  />
                  <Button
                    size='sm'
                    variant='secondary'
                    disabled={
                      !prefixValid || !isValidGroupModelRatio(prefixRatio)
                    }
                    onClick={() => {
                      props.onAddPrefix(prefix.trim(), prefixRatio)
                      setPrefix('')
                      setPrefixRatio('')
                    }}
                  >
                    {t('Add prefix rule')}
                  </Button>
                </div>
                <p className='text-muted-foreground text-xs'>{prefixHint}</p>
              </div>
            ) : null}
          </div>
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

type RuleRowProps = {
  row: GroupModelRatioRow
  defaultRatio: number | undefined
  matchCount: number | null
  onRatioChange: (ratio: string) => void
  onRemove: () => void
}

function RuleRow(props: RuleRowProps) {
  const { t } = useTranslation()
  const valid = isValidGroupModelRatio(props.row.ratio)
  const ratio = Number(props.row.ratio)
  const base = props.defaultRatio ?? 1
  const change = valid && base > 0 ? Math.round((ratio / base - 1) * 100) : null

  return (
    <li className='flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:gap-4'>
      <div className='flex min-w-0 flex-1 flex-col gap-0.5'>
        <span className='font-mono text-sm break-all'>{props.row.pattern}</span>
        {props.matchCount !== null ? (
          <span className='text-muted-foreground text-xs'>
            {t('Prefix rule')} ·{' '}
            {t('{{count}} models', { count: props.matchCount })}
          </span>
        ) : null}
      </div>
      <div className='flex items-start gap-3'>
        <div className='flex flex-col gap-1'>
          <div className='flex items-center gap-1.5'>
            <Input
              type='number'
              min={0}
              step={0.01}
              value={props.row.ratio}
              onChange={(e) => props.onRatioChange(e.target.value)}
              aria-label={`${t('Ratio')}: ${props.row.pattern}`}
              aria-invalid={!valid}
              className='w-24 tabular-nums'
            />
            <span className='text-muted-foreground text-sm'>x</span>
          </div>
          {!valid ? (
            <span className='text-destructive text-xs'>
              {t('Ratio must be greater than 0 and at most {{max}}', {
                max: MAX_GROUP_MODEL_RATIO,
              })}
            </span>
          ) : null}
        </div>
        <div className='flex w-36 flex-col pt-1.5 text-xs tabular-nums'>
          {valid ? (
            <>
              <span>
                {t('{{pct}}% of list price', {
                  pct: formatRatio(ratio * 100),
                })}
              </span>
              {change !== null && change !== 0 ? (
                <span
                  className={
                    change < 0
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : 'text-amber-600 dark:text-amber-400'
                  }
                >
                  {t('{{change}}% vs group ratio', {
                    change: change > 0 ? `+${change}` : change,
                  })}
                </span>
              ) : (
                <span className='text-muted-foreground'>
                  {t('Same as group ratio')}
                </span>
              )}
            </>
          ) : null}
        </div>
        <Button
          size='icon'
          variant='ghost'
          aria-label={t('Delete')}
          onClick={props.onRemove}
        >
          <Trash2 className='text-destructive size-4' />
        </Button>
      </div>
    </li>
  )
}

type ModelPickerDialogProps = {
  group: string
  defaultRatio: number | undefined
  models: string[]
  loading: boolean
  configured: Record<string, string>
  onClose: () => void
  onConfirm: (models: string[], ratio: string) => void
}

function ModelPickerDialog(props: ModelPickerDialogProps) {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const [ratio, setRatio] = useState('')
  const visible = useMemo(() => {
    const keyword = query.trim().toLowerCase()
    return [...props.models]
      .sort()
      .filter((model) => model.toLowerCase().includes(keyword))
  }, [props.models, query])
  const selectable = visible.filter((model) => !(model in props.configured))
  const allSelected =
    selectable.length > 0 && selectable.every((m) => selected.includes(m))
  const ratioValid = isValidGroupModelRatio(ratio)

  const toggle = (model: string, checked: boolean) => {
    setSelected((prev) =>
      checked ? [...prev, model] : prev.filter((item) => item !== model)
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className='sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>
            {t('Add models to {{group}}', { group: props.group })}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Pick one or more models served in this group, then give them one ratio. Group ratio: {{ratio}}x',
              { ratio: formatRatio(props.defaultRatio ?? 1) }
            )}
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-3'>
          <div className='relative'>
            <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2' />
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('Search models')}
              aria-label={t('Search models')}
              className='pl-9'
            />
          </div>
          <div className='flex items-center justify-between text-sm'>
            <label className='flex items-center gap-2'>
              <Checkbox
                checked={allSelected}
                disabled={selectable.length === 0}
                onCheckedChange={(checked) =>
                  setSelected(
                    checked
                      ? [...new Set([...selected, ...selectable])]
                      : selected.filter((m) => !selectable.includes(m))
                  )
                }
              />
              {t('Select all')}
            </label>
            <span className='text-muted-foreground tabular-nums'>
              {t('{{count}} selected', { count: selected.length })}
            </span>
          </div>
          <div className='max-h-72 overflow-y-auto rounded-lg border'>
            {props.loading || visible.length === 0 ? (
              <p className='text-muted-foreground p-4 text-sm'>
                {props.loading ? t('Loading...') : t('No models found')}
              </p>
            ) : (
              <ul className='divide-y'>
                {visible.map((model) => {
                  const current = props.configured[model]
                  const checked = selected.includes(model)
                  return (
                    <li key={model}>
                      <label
                        className={cn(
                          'flex items-center gap-3 px-3 py-2 text-sm',
                          current !== undefined
                            ? 'text-muted-foreground'
                            : 'hover:bg-muted/50 cursor-pointer'
                        )}
                      >
                        <Checkbox
                          checked={checked || current !== undefined}
                          disabled={current !== undefined}
                          onCheckedChange={(value) => toggle(model, !!value)}
                        />
                        <span className='min-w-0 flex-1 font-mono break-all'>
                          {model}
                        </span>
                        {current !== undefined ? (
                          <Badge variant='outline' className='tabular-nums'>
                            {t('Configured')} {current}x
                          </Badge>
                        ) : null}
                      </label>
                    </li>
                  )
                })}
              </ul>
            )}
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <span className='text-sm font-medium'>{t('Ratio')}</span>
            <Input
              type='number'
              min={0}
              step={0.01}
              value={ratio}
              onChange={(e) => setRatio(e.target.value)}
              aria-label={t('Ratio')}
              aria-invalid={ratio !== '' && !ratioValid}
              className='w-28 tabular-nums'
            />
            {ratio !== '' && !ratioValid ? (
              <span className='text-destructive text-xs'>
                {t('Ratio must be greater than 0 and at most {{max}}', {
                  max: MAX_GROUP_MODEL_RATIO,
                })}
              </span>
            ) : null}
            {ratioValid ? (
              <span className='text-muted-foreground text-xs'>
                {t('{{pct}}% of list price', {
                  pct: formatRatio(Number(ratio) * 100),
                })}
              </span>
            ) : null}
          </div>
        </div>

        <DialogFooter>
          <Button variant='outline' onClick={props.onClose}>
            {t('Cancel')}
          </Button>
          <Button
            disabled={selected.length === 0 || !ratioValid}
            onClick={() => props.onConfirm(selected, ratio)}
          >
            {t('Add {{count}} models', { count: selected.length })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

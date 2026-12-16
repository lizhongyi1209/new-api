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
import { ChevronDown, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import {
  getDynamicPricingSummary,
  isDynamicPricingModel,
} from '@/features/pricing/lib/dynamic-price'
import { formatGroupPrice } from '@/features/pricing/lib/price'
import type { PricingModel } from '@/features/pricing/types'
import { searchUsers } from '@/features/users/api'
import { useDebounce } from '@/hooks/use-debounce'
import { api } from '@/lib/api'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  isValidGroupModelRatio,
  parseGroupModelRatios,
} from './group-model-ratio'
import {
  ModelPickerDialog,
  RatioChange,
  formatRatio,
  getGroupModels,
} from './group-model-ratio-settings'
import {
  type GroupRatioConfig,
  type UserGroupRatioDraft,
  type UserGroupRatioUser,
  baseGroupRatio,
  changedUsers,
  draftIsValid,
  draftRules,
  effectiveUserRatio,
  ruleKey,
  toDraft,
} from './user-group-ratio'

const GRID =
  'grid grid-cols-[minmax(0,1fr)_120px_132px_150px_48px] items-center gap-3'

type PreviewRow = {
  user_id: number
  username: string
  group: string
  model: string
  kind: 'added' | 'changed' | 'removed'
  old_ratio: number
  new_ratio: number
  quota_7d: number
  estimated_quota_7d: number
  has_usage: boolean
  pricing?: PricingModel
}

type PreviewData = {
  rows: PreviewRow[]
  quota_7d: number
  estimated_quota_7d: number
}

type UserGroupRatioSettingsProps = {
  groupRatio: string
  groupGroupRatio: string
  groupModelRatio: string
}

function parseRecord<T>(raw: string): Record<string, T> {
  try {
    const parsed = JSON.parse(raw || '{}') as unknown
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, T>)
      : {}
  } catch {
    return {}
  }
}

async function getUserGroupRatios(): Promise<UserGroupRatioUser[]> {
  const res = await api.get('/api/option/user_group_ratio')
  return res.data?.data ?? []
}

export function UserGroupRatioSettings(props: UserGroupRatioSettingsProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [drafts, setDrafts] = useState<UserGroupRatioDraft[]>([])
  const [pickerFor, setPickerFor] = useState<{
    userId: number
    group: string
  } | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)

  const config: GroupRatioConfig = useMemo(
    () => ({
      groupRatio: parseRecord<number>(props.groupRatio),
      special: parseRecord<Record<string, number>>(props.groupGroupRatio),
      groupModel: parseGroupModelRatios(props.groupModelRatio),
    }),
    [props.groupRatio, props.groupGroupRatio, props.groupModelRatio]
  )

  const saved = useQuery({
    queryKey: ['user-group-ratios'],
    queryFn: getUserGroupRatios,
  })
  const savedDrafts = useMemo(
    () => (saved.data ?? []).map(toDraft),
    [saved.data]
  )
  useEffect(() => setDrafts(savedDrafts), [savedDrafts])

  const groupModels = useQuery({
    queryKey: ['group-models'],
    queryFn: getGroupModels,
    staleTime: 60_000,
  })

  const changes = useMemo(
    () => changedUsers(savedDrafts, drafts),
    [savedDrafts, drafts]
  )
  const allValid = drafts.every(draftIsValid)
  const changesKey = useDebounce(JSON.stringify(changes), 400)
  const preview = useQuery({
    queryKey: ['user-group-ratio-preview', changesKey],
    // Wait for the debounced key to catch up so a stale key is never sent.
    enabled:
      allValid && changes.length > 0 && changesKey === JSON.stringify(changes),
    queryFn: async (): Promise<PreviewData> => {
      const res = await api.post('/api/option/user_group_ratio/preview', {
        users: JSON.parse(changesKey),
      })
      if (!res.data?.success) throw new Error(res.data?.message)
      return res.data.data
    },
  })

  const save = useMutation({
    mutationFn: async () => {
      const res = await api.put('/api/option/user_group_ratio', {
        users: changes,
      })
      if (!res.data?.success) throw new Error(res.data?.message)
    },
    onSuccess: async () => {
      toast.success(t('Setting updated successfully'))
      setConfirmOpen(false)
      await queryClient.invalidateQueries({ queryKey: ['user-group-ratios'] })
    },
    onError: (error: Error) =>
      toast.error(error.message || t('Failed to update setting')),
  })

  const updateDraft = (
    userId: number,
    change: (draft: UserGroupRatioDraft) => UserGroupRatioDraft
  ) =>
    setDrafts((prev) => prev.map((d) => (d.user_id === userId ? change(d) : d)))

  const setRatio = (
    userId: number,
    group: string,
    model: string,
    value: string | null
  ) =>
    updateDraft(userId, (d) => {
      const ratios = { ...d.ratios }
      if (value === null) delete ratios[ruleKey(group, model)]
      else ratios[ruleKey(group, model)] = value
      return { ...d, ratios }
    })

  const addUser = (user: { id: number; username: string; group: string }) => {
    if (drafts.some((d) => d.user_id === user.id)) {
      toast.info(t('This user is already in the list'))
      return
    }
    setDrafts((prev) => [
      {
        user_id: user.id,
        username: user.username,
        user_group: user.group,
        groups: [],
        ratios: {},
      },
      ...prev,
    ])
  }

  const ruleCount = (d: UserGroupRatioDraft) => draftRules(d).length

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-col gap-1'>
        <p className='text-muted-foreground max-w-3xl text-sm'>
          {t(
            'Pick a user, set their ratio for a group, and if needed for single models in that group. These are final ratios; they are not combined with other rules.'
          )}
        </p>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Order: user + group + model → user + group → existing rules (per-model group ratios, user-group special ratios) → group ratio. A blank value falls through to the next rule.'
          )}
        </p>
      </div>

      <UserSearch onPick={addUser} />

      <div className='overflow-x-auto'>
        <div className='flex min-w-[820px] flex-col gap-3'>
          <div className={cn(GRID, 'text-muted-foreground px-[18px] text-xs')}>
            <span>{t('User / group / model')}</span>
            <span>{t('Status')}</span>
            <span>{t('Ratio')}</span>
            <span>{t('Compared with group ratio')}</span>
            <span />
          </div>

          {drafts.length === 0 && !saved.isLoading ? (
            <div className='text-muted-foreground rounded-2xl border border-dashed px-4 py-10 text-center text-sm'>
              {t(
                'No users have their own prices yet. Search for a user above to add one.'
              )}
            </div>
          ) : null}

          {drafts.map((draft) => (
            <UserCard
              key={draft.user_id}
              draft={draft}
              saved={savedDrafts.find((d) => d.user_id === draft.user_id)}
              config={config}
              models={groupModels.data ?? {}}
              ruleCount={ruleCount(draft)}
              onRatio={(group, model, value) =>
                setRatio(draft.user_id, group, model, value)
              }
              onAddGroup={(group) =>
                updateDraft(draft.user_id, (d) =>
                  d.groups.includes(group)
                    ? d
                    : { ...d, groups: [...d.groups, group] }
                )
              }
              onRemoveGroup={(group) =>
                updateDraft(draft.user_id, (d) => ({
                  ...d,
                  groups: d.groups.filter((g) => g !== group),
                  ratios: Object.fromEntries(
                    Object.entries(d.ratios).filter(
                      ([key]) => !key.startsWith(`${group}\u0000`)
                    )
                  ),
                }))
              }
              onRemoveUser={() =>
                setDrafts((prev) =>
                  prev.filter((d) => d.user_id !== draft.user_id)
                )
              }
              onPickModels={(group) =>
                setPickerFor({ userId: draft.user_id, group })
              }
            />
          ))}
        </div>
      </div>

      <PreviewPanel
        changesCount={changes.length}
        loading={preview.isFetching}
        error={!allValid}
        data={changes.length > 0 ? preview.data : undefined}
      />

      <div className='flex flex-wrap items-center justify-between gap-3'>
        <span className='text-muted-foreground text-sm'>
          {changes.length > 0
            ? t('{{count}} users with unsaved changes', {
                count: changes.length,
              })
            : t('No unsaved changes')}
        </span>
        <div className='flex gap-2'>
          <Button
            variant='outline'
            disabled={changes.length === 0}
            onClick={() => setDrafts(savedDrafts)}
          >
            {t('Discard changes')}
          </Button>
          <Button
            disabled={changes.length === 0 || save.isPending}
            onClick={() => {
              if (!allValid) {
                toast.error(t('Fix the highlighted rules before saving'))
                return
              }
              setConfirmOpen(true)
            }}
          >
            {t('Review and save')}
          </Button>
        </div>
      </div>

      {pickerFor ? (
        <ModelPickerDialog
          group={pickerFor.group}
          defaultRatio={config.groupRatio[pickerFor.group]}
          models={groupModels.data?.[pickerFor.group] ?? []}
          loading={groupModels.isLoading}
          configured={Object.fromEntries(
            Object.entries(
              drafts.find((d) => d.user_id === pickerFor.userId)?.ratios ?? {}
            )
              .filter(
                ([key, value]) =>
                  key.startsWith(`${pickerFor.group}\u0000`) &&
                  !key.endsWith('\u0000') &&
                  value !== ''
              )
              .map(([key, value]) => [key.split('\u0000')[1], value])
          )}
          onClose={() => setPickerFor(null)}
          onConfirm={(models, ratio) => {
            for (const model of models) {
              setRatio(pickerFor.userId, pickerFor.group, model, ratio)
            }
            setPickerFor(null)
          }}
        />
      ) : null}

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t('Save user prices')}
        desc={t('These changes apply to new requests within 30 seconds.')}
        confirmText={t('Save')}
        isLoading={save.isPending}
        handleConfirm={() => save.mutate()}
        className='data-[size=default]:max-w-[calc(100vw-2rem)] data-[size=default]:sm:max-w-3xl'
      >
        <PreviewTable data={preview.data} compact />
      </ConfirmDialog>
    </div>
  )
}

function UserSearch(props: {
  onPick: (user: { id: number; username: string; group: string }) => void
}) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState('')
  const debounced = useDebounce(keyword.trim(), 300)
  const results = useQuery({
    queryKey: ['user-group-ratio-user-search', debounced],
    enabled: debounced.length > 0,
    queryFn: async () =>
      (await searchUsers({ keyword: debounced, page_size: 8 })).data?.items ??
      [],
  })
  return (
    <div className='bg-muted/40 relative flex flex-wrap items-center gap-2 rounded-xl border p-3'>
      <label htmlFor='user-group-ratio-search' className='text-sm font-medium'>
        {t('Add user')}
      </label>
      <Input
        id='user-group-ratio-search'
        type='search'
        value={keyword}
        onChange={(e) => setKeyword(e.target.value)}
        placeholder={t('Search username / ID / email')}
        className='min-w-0 flex-1'
      />
      {debounced && (results.data?.length ?? 0) > 0 ? (
        <ul className='bg-popover absolute top-full right-3 left-3 z-20 mt-1 max-h-72 overflow-y-auto rounded-xl border shadow-md'>
          {(results.data ?? []).map((user) => (
            <li key={user.id}>
              <button
                type='button'
                className='hover:bg-muted flex w-full items-center gap-3 px-3 py-2 text-left text-sm'
                onClick={() => {
                  props.onPick({
                    id: user.id,
                    username: user.username,
                    group: user.group ?? 'default',
                  })
                  setKeyword('')
                }}
              >
                <span className='font-medium'>{user.username}</span>
                <span className='text-muted-foreground text-xs'>
                  ID {user.id}
                </span>
                <span className='bg-muted text-muted-foreground ml-auto rounded-full px-2 text-xs leading-5'>
                  {user.group}
                </span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

type UserCardProps = {
  draft: UserGroupRatioDraft
  saved: UserGroupRatioDraft | undefined
  config: GroupRatioConfig
  models: Record<string, string[]>
  ruleCount: number
  onRatio: (group: string, model: string, value: string | null) => void
  onAddGroup: (group: string) => void
  onRemoveGroup: (group: string) => void
  onRemoveUser: () => void
  onPickModels: (group: string) => void
}

function UserCard(props: UserCardProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(true)
  const [addingGroup, setAddingGroup] = useState(
    props.draft.groups.length === 0
  )
  const { draft, config } = props
  const addable = Object.keys(config.groupRatio)
    .filter((g) => !draft.groups.includes(g))
    .sort()

  return (
    <div className='bg-card overflow-hidden rounded-2xl border'>
      <div className={cn(GRID, 'h-14 border-b px-[18px]')}>
        <button
          type='button'
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          className='flex min-w-0 items-center gap-2 text-left'
        >
          <ChevronDown
            className={cn(
              'text-muted-foreground size-4 shrink-0 transition-transform',
              !open && '-rotate-90'
            )}
          />
          <span className='truncate text-[15px] font-semibold'>
            {draft.username}
          </span>
          <span className='bg-muted text-muted-foreground shrink-0 rounded-full px-2 text-xs leading-5 whitespace-nowrap'>
            ID {draft.user_id}
          </span>
          <span className='bg-muted text-muted-foreground shrink-0 rounded-full px-2 text-xs leading-5 whitespace-nowrap'>
            {draft.user_group}
          </span>
          <span className='text-muted-foreground text-xs whitespace-nowrap'>
            {t('{{count}} rules', { count: props.ruleCount })}
          </span>
        </button>
        <span />
        <span />
        <span />
        <div className='flex justify-end'>
          <Button
            size='icon'
            variant='ghost'
            aria-label={t('Remove this user')}
            onClick={props.onRemoveUser}
          >
            <Trash2 className='text-muted-foreground size-4' />
          </Button>
        </div>
      </div>

      {open ? (
        <>
          {draft.groups.map((group) => (
            <GroupRows
              key={group}
              group={group}
              draft={draft}
              saved={props.saved}
              config={config}
              models={props.models[group] ?? []}
              onRatio={props.onRatio}
              onRemove={() => props.onRemoveGroup(group)}
              onPickModels={() => props.onPickModels(group)}
            />
          ))}
          <div className='flex min-h-11 flex-wrap items-center gap-2 px-[18px] py-1.5'>
            {addingGroup ? (
              <div className='ml-6 flex flex-wrap items-center gap-2'>
                <Select
                  items={addable.map((g) => ({
                    value: g,
                    label: `${g} · ${formatRatio(config.groupRatio[g])}x`,
                  }))}
                  value={null}
                  onValueChange={(value) => {
                    if (value) {
                      props.onAddGroup(String(value))
                      setAddingGroup(false)
                    }
                  }}
                >
                  <SelectTrigger
                    className='h-8 w-64'
                    aria-label={t('Add group')}
                  >
                    <SelectValue placeholder={t('Select a group')} />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    {addable.map((g) => (
                      <SelectItem key={g} value={g}>
                        {g} · {formatRatio(config.groupRatio[g])}x
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {draft.groups.length > 0 ? (
                  <Button
                    size='sm'
                    variant='ghost'
                    onClick={() => setAddingGroup(false)}
                  >
                    {t('Cancel')}
                  </Button>
                ) : null}
              </div>
            ) : (
              <button
                type='button'
                className='text-primary ml-6 h-8 text-sm'
                onClick={() => setAddingGroup(true)}
              >
                ＋ {t('Add group')}
              </button>
            )}
          </div>
        </>
      ) : null}
    </div>
  )
}

type GroupRowsProps = {
  group: string
  draft: UserGroupRatioDraft
  saved: UserGroupRatioDraft | undefined
  config: GroupRatioConfig
  models: string[]
  onRatio: (group: string, model: string, value: string | null) => void
  onRemove: () => void
  onPickModels: () => void
}

function ruleStatus(
  draft: UserGroupRatioDraft,
  saved: UserGroupRatioDraft | undefined,
  key: string
): 'added' | 'changed' | 'saved' | 'none' {
  const now = draft.ratios[key]?.trim() ?? ''
  const before = saved?.ratios[key]?.trim() ?? ''
  if (now === '' && before === '') return 'none'
  if (before === '') return 'added'
  if (now !== before) return 'changed'
  return 'saved'
}

function GroupRows(props: GroupRowsProps) {
  const { t } = useTranslation()
  const { group, draft, config } = props
  const [showInherited, setShowInherited] = useState(false)
  const defaultRatio = config.groupRatio[group] ?? 1
  const special = config.special[draft.user_group]?.[group]
  const groupKey = ruleKey(group, '')
  const groupValue = draft.ratios[groupKey] ?? ''
  const groupValid =
    groupValue.trim() === '' || isValidGroupModelRatio(groupValue)
  const fallback = baseGroupRatio(config, draft.user_group, group, '')
  const ownModels = Object.keys(draft.ratios)
    .filter((key) => key.startsWith(`${group}\u0000`) && key !== groupKey)
    .map((key) => key.split('\u0000')[1])
  const listed = [...new Set([...props.models, ...ownModels])].sort()
  const inheritedCount = listed.filter(
    (model) => !ownModels.includes(model)
  ).length

  const statusLabel = (status: ReturnType<typeof ruleStatus>) => {
    switch (status) {
      case 'added':
        return <StatusPill tone='blue'>{t('New')}</StatusPill>
      case 'changed':
        return <StatusPill tone='blue'>{t('Modified')}</StatusPill>
      case 'saved':
        return <StatusPill>{t('Saved')}</StatusPill>
      default:
        return null
    }
  }

  return (
    <>
      <div className={cn(GRID, 'bg-muted/40 h-[60px] border-b px-[18px]')}>
        <div className='flex min-w-0 flex-col pl-6'>
          <span className='text-sm font-semibold'>{group}</span>
          <span className='text-muted-foreground truncate text-xs'>
            {t('Group ratio')} {formatRatio(defaultRatio)}x
            {typeof special === 'number'
              ? ` · ${t('Special ratio')} ${formatRatio(special)}x`
              : ''}
          </span>
        </div>
        <span className='text-xs'>
          {statusLabel(ruleStatus(draft, props.saved, groupKey)) ?? (
            <span className='text-muted-foreground'>
              {t('Blank · keeps existing rules')}
            </span>
          )}
        </span>
        <RatioInput
          value={groupValue}
          placeholder={formatRatio(fallback)}
          label={`${draft.username} · ${group}`}
          invalid={!groupValid}
          onChange={(value) => props.onRatio(group, '', value)}
        />
        <CompareCell
          value={groupValue}
          fallback={fallback}
          defaultRatio={defaultRatio}
        />
        <div className='flex justify-end'>
          <Button
            size='icon'
            variant='ghost'
            aria-label={t('Remove group')}
            onClick={props.onRemove}
          >
            <Trash2 className='text-destructive size-4' />
          </Button>
        </div>
      </div>

      {listed
        .filter(
          (model) =>
            showInherited || draft.ratios[ruleKey(group, model)] !== undefined
        )
        .map((model) => {
          const key = ruleKey(group, model)
          const own = draft.ratios[key]
          const inherited = own === undefined
          const effective = effectiveUserRatio(
            config,
            { ...draft, ratios: { ...draft.ratios, [key]: '' } },
            group,
            model
          )
          return (
            <div
              key={model}
              className={cn(
                GRID,
                'h-12 border-b border-border/60 px-[18px]',
                !inherited && 'bg-primary/5'
              )}
            >
              <span className='truncate pl-12 font-mono text-[13px]'>
                {model}
              </span>
              <span className='text-xs'>
                {inherited ? (
                  <span className='text-muted-foreground'>
                    {t('Follows the group')}
                  </span>
                ) : (
                  statusLabel(ruleStatus(draft, props.saved, key))
                )}
              </span>
              {inherited ? (
                <span className='text-muted-foreground pl-3 text-sm tabular-nums'>
                  {formatRatio(effective)}
                </span>
              ) : (
                <RatioInput
                  value={own}
                  label={`${draft.username} · ${model}`}
                  invalid={!isValidGroupModelRatio(own)}
                  onChange={(value) => props.onRatio(group, model, value)}
                />
              )}
              <CompareCell
                value={inherited ? '' : own}
                fallback={effective}
                defaultRatio={defaultRatio}
              />
              <div className='flex justify-end'>
                {inherited ? null : (
                  <Button
                    size='icon'
                    variant='ghost'
                    aria-label={t('Delete')}
                    onClick={() => props.onRatio(group, model, null)}
                  >
                    <Trash2 className='text-destructive size-4' />
                  </Button>
                )}
              </div>
            </div>
          )
        })}

      <div className='flex h-11 items-center gap-5 border-b px-[18px]'>
        <button
          type='button'
          className='text-primary ml-12 h-8 text-sm'
          onClick={props.onPickModels}
        >
          ＋ {t('Add models')}
        </button>
        {inheritedCount > 0 ? (
          <button
            type='button'
            className='text-muted-foreground hover:text-foreground h-8 text-sm'
            onClick={() => setShowInherited((v) => !v)}
            aria-expanded={showInherited}
          >
            {showInherited
              ? t('Hide models that follow the group')
              : t('Show {{count}} models that follow the group', {
                  count: inheritedCount,
                })}
          </button>
        ) : null}
      </div>
    </>
  )
}

function StatusPill(props: { tone?: 'blue'; children: React.ReactNode }) {
  return (
    <span
      className={cn(
        'inline-flex rounded-full px-2 text-xs leading-5',
        props.tone === 'blue'
          ? 'bg-primary/10 text-primary'
          : 'bg-muted text-muted-foreground'
      )}
    >
      {props.children}
    </span>
  )
}

function RatioInput(props: {
  value: string
  placeholder?: string
  label: string
  invalid: boolean
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  return (
    <div className='flex items-center gap-1.5'>
      <Input
        type='number'
        min={0}
        step={0.01}
        value={props.value}
        placeholder={props.placeholder}
        onChange={(e) => props.onChange(e.target.value)}
        aria-label={`${t('Ratio')}: ${props.label}`}
        aria-invalid={props.invalid}
        className='h-8 w-24 tabular-nums'
      />
      <span className='text-muted-foreground text-sm'>x</span>
    </div>
  )
}

function CompareCell(props: {
  value: string
  fallback: number
  defaultRatio: number
}) {
  const { t } = useTranslation()
  if (props.value.trim() !== '' && !isValidGroupModelRatio(props.value)) {
    return (
      <span className='text-destructive text-xs'>
        {t('Ratio must be greater than 0 and at most {{max}}', { max: 100 })}
      </span>
    )
  }
  const ratio = props.value.trim() === '' ? props.fallback : Number(props.value)
  return (
    <span className='text-xs'>
      <RatioChange ratio={ratio} groupRatio={props.defaultRatio} />
    </span>
  )
}

function PreviewPanel(props: {
  changesCount: number
  loading: boolean
  error: boolean
  data: PreviewData | undefined
}) {
  const { t } = useTranslation()
  return (
    <div className='bg-card overflow-hidden rounded-2xl border'>
      <div className='flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 px-[18px] pt-4 pb-3'>
        <h3 className='text-[15px] font-semibold'>
          {t('Change preview · estimated charges')}
        </h3>
        <span className='text-muted-foreground text-xs'>
          {t(
            'Unit prices as on the model square. Estimated charge = this user’s actual charge on the model in the last 7 days × new ratio ÷ old ratio.'
          )}
        </span>
      </div>
      {props.changesCount === 0 ? (
        <p className='text-muted-foreground border-t px-[18px] py-6 text-sm'>
          {t('Change a ratio and the estimated charge change appears here.')}
        </p>
      ) : null}
      {props.changesCount > 0 && props.error ? (
        <p className='text-destructive border-t px-[18px] py-6 text-sm'>
          {t('Fix the highlighted rules before saving')}
        </p>
      ) : null}
      {props.changesCount > 0 && !props.error ? (
        <PreviewTable data={props.data} loading={props.loading} />
      ) : null}
    </div>
  )
}

function PreviewTable(props: {
  data: PreviewData | undefined
  loading?: boolean
  compact?: boolean
}) {
  const { t } = useTranslation()
  const { priceRate, usdExchangeRate } = usePricingData()
  if (!props.data) {
    return (
      <p className='text-muted-foreground border-t px-[18px] py-6 text-sm'>
        {t('Loading...')}
      </p>
    )
  }
  const unitPrice = (row: PreviewRow, ratio: number) =>
    row.pricing
      ? formatUnitPrice(row.pricing, ratio, priceRate, usdExchangeRate)
      : null
  const diff = props.data.estimated_quota_7d - props.data.quota_7d
  return (
    <div className={cn('overflow-x-auto', props.loading && 'opacity-60')}>
      <table
        className={cn(
          'w-full border-collapse text-[13px] tabular-nums',
          props.compact ? 'min-w-[600px]' : 'min-w-[860px]'
        )}
      >
        <thead>
          <tr className='text-muted-foreground'>
            <th className='border-y px-[18px] py-2 text-left font-medium'>
              {t('User / group / model')}
            </th>
            <th className='border-y px-3 py-2 text-right font-medium'>
              {t('Ratio')}
            </th>
            {props.compact ? null : (
              <th className='border-y px-3 py-2 text-right font-medium'>
                {t('Unit price')}
              </th>
            )}
            <th className='border-y px-3 py-2 text-right font-medium'>
              {t('Last 7 days')}
            </th>
            <th className='border-y px-[18px] py-2 text-right font-medium'>
              {t('Difference')}
            </th>
          </tr>
        </thead>
        <tbody>
          {props.data.rows.map((row) => {
            const rowDiff = row.estimated_quota_7d - row.quota_7d
            const oldPrice = unitPrice(row, row.old_ratio)
            const newPrice = unitPrice(row, row.new_ratio)
            return (
              <tr
                key={`${row.user_id}-${row.group}-${row.model}`}
                className='border-border/60 border-b'
              >
                <td className='px-[18px] py-2.5'>
                  {row.username} / {row.group} /{' '}
                  {row.model ? (
                    <span className='font-mono text-[12.5px]'>{row.model}</span>
                  ) : (
                    <span className='text-muted-foreground'>
                      {t('All models')}
                    </span>
                  )}
                  {row.kind === 'removed' ? (
                    <span className='text-muted-foreground ml-2 text-xs'>
                      ({t('Removed')})
                    </span>
                  ) : null}
                </td>
                <td className='px-3 py-2.5 text-right whitespace-nowrap'>
                  <span className='text-muted-foreground'>
                    {formatRatio(row.old_ratio)} →
                  </span>{' '}
                  <b>{formatRatio(row.new_ratio)}</b>
                </td>
                {props.compact ? null : (
                  <td className='px-3 py-2.5 text-right whitespace-nowrap'>
                    {oldPrice === null || newPrice === null ? (
                      <span className='text-muted-foreground'>
                        {row.old_ratio === row.new_ratio
                          ? t('Unchanged')
                          : t('Varies by model')}
                      </span>
                    ) : (
                      <>
                        <span className='text-muted-foreground'>
                          {oldPrice} →
                        </span>{' '}
                        <b>{newPrice}</b>
                      </>
                    )}
                  </td>
                )}
                <td className='px-3 py-2.5 text-right whitespace-nowrap'>
                  {row.has_usage ? (
                    <>
                      {formatQuota(row.quota_7d)} →{' '}
                      <b>{formatQuota(row.estimated_quota_7d)}</b>
                    </>
                  ) : (
                    <span className='text-muted-foreground'>
                      {t('No usage in the last 7 days')}
                    </span>
                  )}
                </td>
                <td
                  className={cn(
                    'px-[18px] py-2.5 text-right font-medium whitespace-nowrap',
                    diffTone(row.has_usage ? rowDiff : 0)
                  )}
                >
                  {row.has_usage ? signedQuota(rowDiff) : '—'}
                </td>
              </tr>
            )
          })}
          <tr>
            <td
              colSpan={props.compact ? 3 : 4}
              className='px-[18px] py-3 text-right font-semibold'
            >
              {t('Total (last 7 days of usage)')}
            </td>
            <td
              className={cn(
                'px-[18px] py-3 text-right font-semibold whitespace-nowrap',
                diffTone(diff)
              )}
            >
              {signedQuota(diff)}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  )
}

/** Higher charges read amber, lower green, unchanged grey. */
function diffTone(diff: number): string {
  if (diff > 0) return 'text-amber-600 dark:text-amber-400'
  if (diff < 0) return 'text-emerald-600 dark:text-emerald-400'
  return 'text-muted-foreground'
}

function signedQuota(quota: number): string {
  if (quota === 0) return formatQuota(0)
  return `${quota > 0 ? '+' : '−'}${formatQuota(Math.abs(quota))}`
}

/** A model's unit price at a group ratio, in the model square's format. */
function formatUnitPrice(
  model: PricingModel,
  ratio: number,
  priceRate: number,
  usdExchangeRate: number
): string {
  if (isDynamicPricingModel(model)) {
    const summary = getDynamicPricingSummary(model, {
      modelName: model.model_name,
      tokenUnit: 'M',
      groupRatioMultiplier: ratio,
      priceRate,
      usdExchangeRate,
    })
    const entries = summary?.primaryEntries.slice(0, 2) ?? []
    return entries.length > 0
      ? entries.map((e) => e.formatted).join(' / ')
      : '—'
  }
  const ratios = { _: ratio }
  if (model.quota_type === 1) {
    return formatBillingCurrencyFromUSD((model.model_price ?? 0) * ratio, {
      digitsLarge: 4,
      digitsSmall: 4,
      abbreviate: false,
    })
  }
  const input = formatGroupPrice(
    model,
    '_',
    'input',
    'M',
    false,
    priceRate,
    usdExchangeRate,
    ratios
  )
  const output = formatGroupPrice(
    model,
    '_',
    'output',
    'M',
    false,
    priceRate,
    usdExchangeRate,
    ratios
  )
  return `${input} / ${output}`
}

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
import type { Table } from '@tanstack/react-table'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getUserGroups } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import {
  requireServerSuccess,
  translateServerText,
} from '@/lib/server-error-message'

import { batchUpdateApiKeys } from '../api'
import { ERROR_MESSAGES } from '../constants'
import type { ApiKey, ApiKeyOutputStorage } from '../types'
import {
  ApiKeyGroupCombobox,
  type ApiKeyGroupOption,
} from './api-key-group-combobox'
import { useApiKeys } from './api-keys-provider'

// The server edits at most this many keys per call.
const BATCH_SIZE = 100

type ApiKeysBatchEditDialogProps<TData> = {
  open: boolean
  onOpenChange: (open: boolean) => void
  table: Table<TData>
}

export function ApiKeysBatchEditDialog<TData>({
  open,
  onOpenChange,
  table,
}: ApiKeysBatchEditDialogProps<TData>) {
  const { t } = useTranslation()
  const { triggerRefresh } = useApiKeys()
  const [changeGroup, setChangeGroup] = useState(false)
  const [group, setGroup] = useState('')
  const [changeStorage, setChangeStorage] = useState(false)
  const [storage, setStorage] = useState<ApiKeyOutputStorage>('r2')
  const [isSaving, setIsSaving] = useState(false)
  const selectedRows = table.getFilteredSelectedRowModel().rows

  const { data: groupsData } = useQuery({
    queryKey: ['user-groups'],
    queryFn: async () => requireServerSuccess(await getUserGroups()),
    enabled: open,
    staleTime: 0,
  })
  const groups = useMemo<ApiKeyGroupOption[]>(
    () =>
      Object.entries(groupsData?.data || {}).map(([key, info]) => ({
        value: key,
        label: key,
        desc: info.desc ? translateServerText(t, info.desc) : key,
        ratio: info.ratio,
      })),
    [groupsData, t]
  )

  const storageItems: { value: ApiKeyOutputStorage; label: string }[] = [
    { value: 'channel', label: t('Follow channel') },
    { value: 'r2', label: t('Global acceleration') },
    { value: 'oss', label: t('Domestic acceleration') },
    { value: 'passthrough', label: t('Keep upstream result') },
  ]

  const canSave =
    selectedRows.length > 0 &&
    ((changeGroup && group !== '') || changeStorage) &&
    !isSaving

  const handleSave = async () => {
    const ids = selectedRows.map((row) => (row.original as ApiKey).id)
    setIsSaving(true)
    let updated = 0
    try {
      for (let start = 0; start < ids.length; start += BATCH_SIZE) {
        const result = await batchUpdateApiKeys({
          ids: ids.slice(start, start + BATCH_SIZE),
          ...(changeGroup
            ? { group, cross_group_retry: group === 'auto' }
            : {}),
          ...(changeStorage ? { output_storage: storage } : {}),
        })
        if (!result.success) {
          handleServerError(result, t(ERROR_MESSAGES.UNEXPECTED))
          return
        }
        updated += result.data ?? 0
      }
      toast.success(t('Updated {{count}} API key(s)', { count: updated }))
      table.resetRowSelection()
      onOpenChange(false)
    } catch (error) {
      handleServerError(error, t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      // Refresh after partial failures too, so finished chunks show up.
      if (updated > 0) triggerRefresh()
      setIsSaving(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('Edit {{count}} API key(s)', { count: selectedRows.length })}
      description={t(
        'Only the checked fields change. Everything else on each key stays as it is.'
      )}
      contentClassName='sm:max-w-md'
      footer={
        <>
          <Button variant='outline' onClick={() => onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button onClick={handleSave} disabled={!canSave}>
            {isSaving ? t('Saving...') : t('Save')}
          </Button>
        </>
      }
    >
      <div className='space-y-5'>
        <div className='space-y-2'>
          <Label className='flex items-center gap-2'>
            <Checkbox
              id='batch-edit-group'
              checked={changeGroup}
              onCheckedChange={(checked) => setChangeGroup(checked === true)}
            />
            {t('Change group')}
          </Label>
          {changeGroup && (
            <>
              <ApiKeyGroupCombobox
                options={groups}
                value={group}
                onValueChange={setGroup}
                placeholder={t('Select a group')}
              />
              {group === 'auto' && (
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Auto uses the global group order with cross-group retry on.'
                  )}
                </p>
              )}
            </>
          )}
        </div>

        <div className='space-y-2'>
          <Label className='flex items-center gap-2'>
            <Checkbox
              id='batch-edit-storage'
              checked={changeStorage}
              onCheckedChange={(checked) => setChangeStorage(checked === true)}
            />
            {t('Change result storage')}
          </Label>
          {changeStorage && (
            <Select
              items={storageItems}
              value={storage}
              onValueChange={(value) => setStorage(value as ApiKeyOutputStorage)}
            >
              <SelectTrigger className='w-full' id='batch-edit-storage-value'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {storageItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          )}
        </div>
      </div>
    </Dialog>
  )
}

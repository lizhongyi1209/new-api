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
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { useApiInfo } from '@/features/dashboard/hooks/use-status-data'

/** The site's API addresses, shown above the key list. */
export function ApiAddressBar() {
  const { t } = useTranslation()
  const { items } = useApiInfo()
  if (items.length === 0) return null
  return (
    <div className='bg-muted/40 mb-3 flex flex-wrap items-center gap-x-5 gap-y-2 rounded-xl border px-4 py-2.5 text-[13px]'>
      <span className='text-muted-foreground'>{t('API address')}</span>
      {items.map((item) => (
        <span
          key={item.url}
          className='inline-flex min-w-0 items-center gap-1.5'
        >
          <span className='font-medium'>{item.route}</span>
          <span className='text-muted-foreground truncate font-mono text-xs'>
            {item.url}
          </span>
          <CopyButton value={item.url} className='size-6' />
        </span>
      ))}
    </div>
  )
}

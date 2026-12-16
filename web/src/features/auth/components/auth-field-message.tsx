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
import { CircleAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { useFormField } from '@/components/ui/form'

/**
 * A field error of the sign-in and sign-up forms, shown right under the input
 * with an alert icon. `render` may replace the text for a given error type.
 */
export function AuthFieldMessage({
  render,
}: {
  render?: (type: string) => ReactNode
}) {
  const { t } = useTranslation()
  const { error, formMessageId } = useFormField()
  if (!error) return null

  const custom = render?.(String(error.type ?? ''))
  return (
    <p
      id={formMessageId}
      role='alert'
      className='m-0 flex items-center gap-1.5 text-[13px] leading-5 text-[#dc2626] max-[899px]:text-[12.5px]'
    >
      <CircleAlert className='h-3.5 w-3.5 shrink-0' aria-hidden='true' />
      <span className='min-w-0'>
        {custom ?? t(String(error.message ?? ''))}
      </span>
    </p>
  )
}

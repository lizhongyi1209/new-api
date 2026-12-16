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
import { Link } from '@tanstack/react-router'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import {
  SidebarHeader,
  SidebarTrigger,
  useSidebar,
} from '@/components/ui/sidebar'
import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'

/** The O1KEY gradient ring. */
export function BrandRing({ size = 24 }: { size?: number }) {
  // Each ring needs its own gradient id: a gradient defined inside a hidden
  // element (the phone bar on desktop) does not paint.
  const gradientId = useId()
  return (
    <svg
      width={size}
      height={size}
      viewBox='0 0 28 28'
      aria-hidden='true'
      className='shrink-0'
    >
      <defs>
        <linearGradient id={gradientId} x1='0' y1='0' x2='1' y2='1'>
          <stop offset='0' stopColor='#3b82f6' />
          <stop offset='.5' stopColor='#8b5cf6' />
          <stop offset='1' stopColor='#ec4899' />
        </linearGradient>
      </defs>
      <circle
        cx='14'
        cy='14'
        r='10'
        fill='none'
        stroke={`url(#${gradientId})`}
        strokeWidth='5'
      />
    </svg>
  )
}

/**
 * Top of the console sidebar: logo, site name and version, and the collapse
 * button. A collapsed sidebar keeps only the expand button.
 */
export function SidebarBrandHeader() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { state, isMobile } = useSidebar()
  const collapsed = state === 'collapsed' && !isMobile
  const name = status?.system_name || 'o1key'
  const version = typeof status?.version === 'string' ? status.version : ''

  if (collapsed) {
    return (
      <SidebarHeader className='h-14 items-center justify-center p-2'>
        <SidebarTrigger aria-label={t('Expand sidebar')} />
      </SidebarHeader>
    )
  }

  return (
    <SidebarHeader className='h-14 flex-row items-center gap-2 px-3 py-2'>
      <Link
        to='/dashboard'
        className='flex min-w-0 flex-1 items-center gap-2 rounded-md outline-none focus-visible:ring-2'
      >
        <BrandRing />
        <span className='flex min-w-0 flex-col'>
          <span className='truncate text-[15px] leading-tight font-bold'>
            {name}
          </span>
          {version && (
            <span className='text-muted-foreground truncate font-mono text-[10px] tracking-tight'>
              {version}
            </span>
          )}
        </span>
      </Link>
      <SidebarTrigger
        aria-label={t('Collapse sidebar')}
        className={cn('text-muted-foreground', isMobile && 'hidden')}
      />
    </SidebarHeader>
  )
}

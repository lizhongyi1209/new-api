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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { FILTER_ALL } from '../constants'
import type { PricingModel, PricingVendor } from '../types'

type VendorFilterBarProps = {
  vendors: PricingVendor[]
  models: PricingModel[]
  value: string
  onChange: (value: string) => void
}

/** The vendors of the model square as one row of chips, always visible. */
export function VendorFilterBar(props: VendorFilterBarProps) {
  const { t } = useTranslation()
  const counts = useMemo(() => {
    const result = new Map<string, number>()
    for (const model of props.models) {
      if (!model.vendor_name) continue
      result.set(model.vendor_name, (result.get(model.vendor_name) ?? 0) + 1)
    }
    return result
  }, [props.models])

  const options = [
    { value: FILTER_ALL, label: t('All Vendors'), count: props.models.length },
    ...props.vendors
      .map((vendor) => ({
        value: vendor.name,
        label: vendor.name,
        count: counts.get(vendor.name) ?? 0,
        icon: vendor.icon ? getLobeIcon(vendor.icon, 14) : undefined,
      }))
      .filter((vendor) => vendor.count > 0),
  ]

  return (
    <div
      role='group'
      aria-label={t('Vendor')}
      className='-mx-1 flex items-center gap-2 overflow-x-auto px-1 pb-1 sm:flex-wrap sm:overflow-visible sm:pb-0'
    >
      {options.map((option) => {
        const active = props.value === option.value
        return (
          <button
            key={option.value}
            type='button'
            aria-pressed={active}
            onClick={() => props.onChange(option.value)}
            className={cn(
              'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full border px-3 text-[13px] whitespace-nowrap transition-colors',
              active
                ? 'bg-sidebar-accent text-sidebar-accent-foreground border-transparent font-medium'
                : 'border-border bg-background text-foreground hover:bg-muted'
            )}
          >
            {'icon' in option && option.icon && (
              <span className='shrink-0'>{option.icon}</span>
            )}
            <span>{option.label}</span>
            <span
              className={cn(
                'text-xs tabular-nums',
                active ? 'opacity-80' : 'text-muted-foreground'
              )}
            >
              {option.count}
            </span>
          </button>
        )
      })}
    </div>
  )
}

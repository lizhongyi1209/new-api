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
import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** A white panel of the dashboard. */
export function Panel(props: {
  title?: ReactNode
  aside?: ReactNode
  actions?: ReactNode
  className?: string
  id?: string
  children: ReactNode
}) {
  return (
    <section
      id={props.id}
      className={cn(
        'bg-card flex min-w-0 flex-col gap-3 rounded-xl border p-4',
        props.className
      )}
    >
      {(props.title || props.actions) && (
        <div className='flex flex-wrap items-center gap-x-3 gap-y-2'>
          {props.title && (
            <h2 className='text-sm font-semibold'>{props.title}</h2>
          )}
          {props.aside && (
            <span className='text-muted-foreground text-xs'>{props.aside}</span>
          )}
          {props.actions && (
            <div className='ms-auto flex flex-wrap items-center gap-2'>
              {props.actions}
            </div>
          )}
        </div>
      )}
      {props.children}
    </section>
  )
}

/** A small segmented switch. */
export function Segmented<T extends string>(props: {
  value: T
  options: { value: T; label: ReactNode }[]
  onChange: (value: T) => void
  label: string
}) {
  return (
    <div
      role='radiogroup'
      aria-label={props.label}
      className='bg-muted flex gap-0.5 rounded-lg p-[3px] text-[12.5px]'
    >
      {props.options.map((option) => {
        const active = option.value === props.value
        return (
          <button
            key={option.value}
            type='button'
            role='radio'
            aria-checked={active}
            onClick={() => props.onChange(option.value)}
            className={cn(
              'cursor-pointer rounded-md px-2.5 py-1 whitespace-nowrap transition-colors',
              active
                ? 'bg-background text-foreground font-semibold shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            )}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}

/** A figure with a label and a note, used by the KPI cards. */
export function Stat(props: {
  label: ReactNode
  value: ReactNode
  note?: ReactNode
  change?: number | null
  /** A rising value is bad (refunds). */
  inverse?: boolean
  className?: string
}) {
  const change = props.change
  let changeTone = ''
  if (change != null && change !== 0) {
    const good = props.inverse ? change < 0 : change > 0
    changeTone = good
      ? 'text-green-700 dark:text-green-400'
      : 'text-red-700 dark:text-red-400'
  }
  return (
    <div
      className={cn(
        'bg-card flex min-w-0 flex-col gap-1.5 rounded-xl border p-4',
        props.className
      )}
    >
      <span className='text-muted-foreground text-[12.5px]'>{props.label}</span>
      <span className='truncate font-mono text-[22px] font-semibold tabular-nums'>
        {props.value}
      </span>
      {(props.note || change != null) && (
        <span className='text-muted-foreground text-xs'>
          {props.note}
          {change != null && (
            <span className={cn('ms-1.5 font-medium', changeTone)}>
              {change > 0 ? '+' : ''}
              {(change * 100).toFixed(1)}%
            </span>
          )}
        </span>
      )}
    </div>
  )
}

/** A small figure inside a panel. */
export function Figure(props: {
  label: ReactNode
  value: ReactNode
  note?: ReactNode
  valueClass?: string
  className?: string
}) {
  return (
    <div
      className={cn(
        'bg-muted/50 flex min-w-0 flex-col gap-0.5 rounded-lg px-3 py-2.5',
        props.className
      )}
    >
      <span className='text-muted-foreground text-[12.5px]'>{props.label}</span>
      <span
        className={cn(
          'truncate font-mono text-lg font-semibold tabular-nums',
          props.valueClass
        )}
      >
        {props.value}
      </span>
      {props.note && (
        <span className='text-muted-foreground text-xs'>{props.note}</span>
      )}
    </div>
  )
}

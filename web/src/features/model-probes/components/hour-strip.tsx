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

import { cn } from '@/lib/utils'

import type { ProbeRunStatus } from '../types'
import { STATUS_META } from './status'

type HourStripProps = {
  hourly: ProbeRunStatus[]
}

/** Last 24 hourly results, oldest on the left. */
export function HourStrip(props: HourStripProps) {
  const { t } = useTranslation()
  const total = props.hourly.length
  const cells = props.hourly.map((status, position) => ({
    status,
    hoursAgo: total - 1 - position,
  }))

  return (
    <div className='flex flex-col gap-1.5'>
      <div className='grid h-2.5 grid-cols-24 gap-[3px]'>
        {cells.map((cell) => {
          const status = cell.status
          const hoursAgo = cell.hoursAgo
          const label =
            hoursAgo === 0
              ? t('This hour: {{status}}', {
                  status: t(STATUS_META[status].label),
                })
              : t('{{count}} hours ago: {{status}}', {
                  count: hoursAgo,
                  status: t(STATUS_META[status].label),
                })
          return (
            <span
              key={hoursAgo}
              title={label}
              aria-label={label}
              className={cn('rounded-[2px]', STATUS_META[status].bar)}
            />
          )
        })}
      </div>
      <div className='text-muted-foreground flex justify-between text-[11px]'>
        <span>{t('24h ago')}</span>
        <span>{t('Now')}</span>
      </div>
    </div>
  )
}

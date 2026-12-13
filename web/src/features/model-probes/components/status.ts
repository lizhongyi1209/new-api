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
import type { ProbeRunStatus } from '../types'

/** Label keys (i18n) and colour classes for each run status. */
export const STATUS_META: Record<
  ProbeRunStatus,
  { label: string; bar: string; dot: string; text: string }
> = {
  success: {
    label: 'Passed',
    bar: 'bg-emerald-500/80',
    dot: 'bg-emerald-500',
    text: 'text-emerald-600 dark:text-emerald-400',
  },
  retried_success: {
    label: 'Passed after retry',
    bar: 'bg-amber-500/80',
    dot: 'bg-amber-500',
    text: 'text-amber-600 dark:text-amber-400',
  },
  failed: {
    label: 'Failed',
    bar: 'bg-red-500/80',
    dot: 'bg-red-500',
    text: 'text-red-600 dark:text-red-400',
  },
  running: {
    label: 'Running',
    bar: 'bg-sky-500/80',
    dot: 'bg-sky-500 animate-pulse',
    text: 'text-sky-600 dark:text-sky-400',
  },
  idle: {
    label: 'Not scheduled',
    bar: 'bg-muted-foreground/15',
    dot: 'bg-muted-foreground/40',
    text: 'text-muted-foreground',
  },
}

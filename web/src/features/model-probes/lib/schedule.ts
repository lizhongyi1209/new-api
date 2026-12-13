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
import type { ProbeSchedule } from '../types'

const MINUTES_PER_DAY = 24 * 60

function parseClock(value: string): number {
  const match = /^(\d{1,2}):(\d{2})$/.exec(value)
  if (!match) return 0
  const hours = Math.min(Number(match[1]), 24)
  const minutes = Math.min(Number(match[2]), 59)
  return (hours * 60 + minutes) % MINUTES_PER_DAY
}

/**
 * Next local time a probe runs. Runs start at the window's opening time and
 * repeat every `intervalMinutes` until the window closes. An end at or before
 * the start crosses midnight ("08:00"–"00:00" runs until midnight); equal
 * start and end mean the whole day.
 */
export function nextProbeRunAt(now: Date, schedule: ProbeSchedule): Date {
  const interval = Math.max(1, Math.floor(schedule.intervalMinutes))
  const start = parseClock(schedule.windowStart)
  let end = parseClock(schedule.windowEnd)
  if (end <= start) end += MINUTES_PER_DAY

  const midnight = new Date(now)
  midnight.setHours(0, 0, 0, 0)
  const nowMinutes = (now.getTime() - midnight.getTime()) / 60000

  // A window that crosses midnight may have opened yesterday.
  for (const dayOffset of [-1, 0, 1]) {
    const windowStart = dayOffset * MINUTES_PER_DAY + start
    const windowEnd = dayOffset * MINUTES_PER_DAY + end
    const slots = Math.max(0, Math.ceil((nowMinutes - windowStart) / interval))
    const candidate = windowStart + slots * interval
    if (candidate >= nowMinutes && candidate < windowEnd) {
      return new Date(midnight.getTime() + candidate * 60000)
    }
  }
  return new Date(midnight.getTime() + (MINUTES_PER_DAY + start) * 60000)
}

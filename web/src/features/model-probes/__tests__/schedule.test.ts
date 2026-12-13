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
import { describe, expect, it } from 'vitest'

import { nextProbeRunAt } from '../lib/schedule'

const at = (day: number, hours: number, minutes = 0) =>
  new Date(2026, 11, day, hours, minutes, 0, 0)

describe('nextProbeRunAt', () => {
  const hourlyUntilMidnight = {
    intervalMinutes: 60,
    windowStart: '08:00',
    windowEnd: '00:00',
  }

  it.each([
    [
      'before the window opens, runs at the opening time',
      at(13, 6, 30),
      at(13, 8),
    ],
    ['inside the window, runs at the next interval', at(13, 10, 5), at(13, 11)],
    ['exactly on a slot, runs at that slot', at(13, 11), at(13, 11)],
    [
      'after the last slot, runs at tomorrow opening',
      at(13, 23, 30),
      at(14, 8),
    ],
  ])('with 08:00 to midnight hourly, %s', (_name, now, expected) => {
    expect(nextProbeRunAt(now, hourlyUntilMidnight)).toEqual(expected)
  })

  it('with a window crossing midnight, keeps running after midnight', () => {
    const schedule = {
      intervalMinutes: 120,
      windowStart: '22:00',
      windowEnd: '04:00',
    }
    expect(nextProbeRunAt(at(14, 1, 10), schedule)).toEqual(at(14, 2))
  })

  it('with equal start and end, runs all day', () => {
    const schedule = {
      intervalMinutes: 60,
      windowStart: '00:00',
      windowEnd: '00:00',
    }
    expect(nextProbeRunAt(at(13, 3, 20), schedule)).toEqual(at(13, 4))
  })

  it('with intervals that do not divide the window, never runs past the end', () => {
    const schedule = {
      intervalMinutes: 360,
      windowStart: '08:00',
      windowEnd: '18:00',
    }
    expect(nextProbeRunAt(at(13, 15), schedule)).toEqual(at(14, 8))
  })
})

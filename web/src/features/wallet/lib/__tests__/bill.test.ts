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

import { buildBillDays, getBillRange } from '../bill'
import type { BillModelUsage } from '../../types'

const usage = (model_name: string, quota: number, count = 1): BillModelUsage => ({
  model_name,
  kind: 'text',
  count,
  quota,
  prompt_tokens: 0,
  completion_tokens: 0,
  cache_read_tokens: 0,
  cache_creation_tokens: 0,
})

describe('getBillRange', () => {
  it('covers the last local days ending today', () => {
    const range = getBillRange(3, new Date(2026, 11, 9, 15, 30))
    expect(range.dates).toEqual(['2026-12-07', '2026-12-08', '2026-12-09'])
    expect(range.startTimestamp).toBe(new Date(2026, 11, 7).getTime() / 1000)
  })
})

describe('buildBillDays', () => {
  it('keeps empty days and drops fully refunded models', () => {
    const days = buildBillDays(
      {
        days: [
          {
            date: '2026-12-08',
            models: [usage('gpt-a', 300, 2), usage('video-a', 0)],
          },
        ],
        tokens: [],
        groups: [],
      },
      ['2026-12-08', '2026-12-09']
    )
    expect(days).toEqual([
      { date: '2026-12-08', count: 2, quota: 300, models: [usage('gpt-a', 300, 2)] },
      { date: '2026-12-09', count: 0, quota: 0, models: [] },
    ])
  })
})

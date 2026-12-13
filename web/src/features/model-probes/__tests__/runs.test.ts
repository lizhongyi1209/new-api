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

import { sortByLatestResult, summarizeTargets } from '../lib/runs'
import type { ProbeRun, ProbeTarget } from '../types'

const target: ProbeTarget = {
  id: 't1',
  model: 'gpt-6.3-astra',
  channel_id: 533,
  reasoning_effort: '',
  api_format: '',
}

const run = (
  id: number,
  roundAt: Date,
  status: ProbeRun['status']
): ProbeRun => ({
  id,
  probe_id: 1,
  round_at: Math.floor(roundAt.getTime() / 1000),
  target_id: 't1',
  model: 'gpt-6.3-astra',
  channel_id: 533,
  channel_name: 'flownode',
  reasoning_effort: '',
  api_format: '',
  status,
  attempts: 1,
  latency_ms: 1000,
  prompt_tokens: 1,
  completion_tokens: 1,
  reasoning_tokens: 0,
  quota: 0,
  error: '',
  has_html: true,
  updated_at: 0,
})

describe('summarizeTargets', () => {
  const now = new Date(2026, 11, 13, 12, 30)

  it('with no runs, leaves every hour idle and no latest run', () => {
    const [result] = summarizeTargets([target], [], now)
    expect(result.latest).toBeUndefined()
    expect(result.hourly).toEqual(Array.from({ length: 24 }, () => 'idle'))
  })

  it('with runs, places each in its hour and keeps the newest per hour', () => {
    const runs = [
      run(3, new Date(2026, 11, 13, 12, 0), 'success'),
      run(2, new Date(2026, 11, 13, 11, 40), 'failed'),
      run(1, new Date(2026, 11, 13, 11, 0), 'success'),
    ]
    const [result] = summarizeTargets([target], runs, now)
    expect(result.latest?.id).toBe(3)
    expect(result.hourly[23]).toBe('success')
    expect(result.hourly[22]).toBe('failed')
    expect(result.hourly[21]).toBe('idle')
  })

  it('with runs older than 24 hours, leaves them out of the strip', () => {
    const runs = [run(1, new Date(2026, 11, 12, 11, 0), 'success')]
    const [result] = summarizeTargets([target], runs, now)
    expect(result.hourly.every((status) => status === 'idle')).toBe(true)
  })
})

describe('sortByLatestResult', () => {
  const now = new Date(2026, 11, 13, 12, 30)
  const second: ProbeTarget = { ...target, id: 't2' }
  const never: ProbeTarget = { ...target, id: 't3' }

  it('with mixed results, puts the newest run first and targets never run last', () => {
    const runs = [
      { ...run(2, new Date(2026, 11, 13, 12, 0), 'success'), target_id: 't2' },
      run(1, new Date(2026, 11, 13, 11, 0), 'success'),
    ]
    const sorted = sortByLatestResult(
      summarizeTargets([never, target, second], runs, now)
    )
    expect(sorted.map((result) => result.target.id)).toEqual(['t2', 't1', 't3'])
  })
})

describe('summarizeTargets while a round runs', () => {
  it('with a running newest run, keeps the previous finished run to show', () => {
    const now = new Date(2026, 11, 13, 18, 3)
    const runs = [
      run(2, new Date(2026, 11, 13, 18, 0), 'running'),
      run(1, new Date(2026, 11, 13, 17, 0), 'success'),
    ]
    const [result] = summarizeTargets([target], runs, now)
    expect(result.latest?.id).toBe(2)
    expect(result.finished?.id).toBe(1)
  })
})

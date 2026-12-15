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
import { describe, expect, test } from 'vitest'

import {
  diffGroupModelRatios,
  isValidGroupModelPattern,
  isValidGroupModelRatio,
  matchGroupModelRule,
  parseGroupModelRatios,
  ratiosToRows,
  rowsToRatios,
} from '../group-model-ratio'

describe('group model ratio rules', () => {
  test('an exact name wins, then the longest prefix (same as the server)', () => {
    const patterns = [
      'doubao-seedance-*',
      'doubao-seedance-2-0-*',
      'doubao-seedance-2-0-mini*',
      'doubao-seedance-2-0-mini-special',
    ]
    expect(
      matchGroupModelRule(patterns, 'doubao-seedance-2-0-mini-260615-max')
    ).toBe('doubao-seedance-2-0-mini*')
    expect(
      matchGroupModelRule(patterns, 'doubao-seedance-2-0-mini-special')
    ).toBe('doubao-seedance-2-0-mini-special')
    expect(matchGroupModelRule(patterns, 'doubao-seedance-2-0-fast')).toBe(
      'doubao-seedance-2-0-*'
    )
    expect(matchGroupModelRule(patterns, 'doubao-seedance-2-5')).toBe(
      'doubao-seedance-*'
    )
    expect(matchGroupModelRule(patterns, 'dreamina-seedance-2-5')).toBeNull()
  })

  test('rows round-trip the stored option', () => {
    const stored =
      '{"seedance":{"doubao-seedance-2-5*":0.7,"doubao-seedance-2-0-fast*":0.5}}'
    const rows = ratiosToRows(parseGroupModelRatios(stored))
    expect(rows.map((row) => [row.group, row.pattern, row.ratio])).toEqual([
      ['seedance', 'doubao-seedance-2-0-fast*', '0.5'],
      ['seedance', 'doubao-seedance-2-5*', '0.7'],
    ])
    expect(rowsToRatios(rows)).toEqual(JSON.parse(stored))
    expect(parseGroupModelRatios('')).toEqual({})
    expect(parseGroupModelRatios('not json')).toEqual({})
  })

  test('validation rejects what the server rejects', () => {
    for (const ok of ['0.5', '100', '0.01'])
      expect(isValidGroupModelRatio(ok)).toBe(true)
    for (const bad of ['', '0', '-1', '100.5', 'abc'])
      expect(isValidGroupModelRatio(bad)).toBe(false)
    for (const ok of ['model', 'prefix*'])
      expect(isValidGroupModelPattern(ok)).toBe(true)
    for (const bad of ['', '*', 'a*b', '  '])
      expect(isValidGroupModelPattern(bad)).toBe(false)
  })

  test('the save summary lists added, changed and removed rules', () => {
    const saved = {
      seedance: { 'doubao-seedance-2-5': 0.7, 'doubao-seedance-2-0-fast': 0.5 },
      old: { m: 1 },
    }
    const next = {
      seedance: {
        'doubao-seedance-2-5': 0.6,
        'doubao-seedance-2-0-fast': 0.5,
        'doubao-seedance-2-0-mini': 0.4,
      },
    }
    expect(diffGroupModelRatios(saved, next)).toEqual({
      added: [
        { group: 'seedance', pattern: 'doubao-seedance-2-0-mini', after: 0.4 },
      ],
      changed: [
        {
          group: 'seedance',
          pattern: 'doubao-seedance-2-5',
          before: 0.7,
          after: 0.6,
        },
      ],
      removed: [{ group: 'old', pattern: 'm', before: 1 }],
    })
    expect(diffGroupModelRatios(saved, saved)).toEqual({
      added: [],
      changed: [],
      removed: [],
    })
  })
})

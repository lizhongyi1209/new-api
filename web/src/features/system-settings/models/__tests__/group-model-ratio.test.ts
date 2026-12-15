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
  matchGroupModelRule,
  parseGroupModelRatios,
  previewGroupModelRules,
  ratiosToRows,
  rowsToRatios,
  validateGroupModelRatioRow,
  type GroupModelRatioRow,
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

  test('the preview lists each model under the rule that applies to it', () => {
    const preview = previewGroupModelRules(
      ['doubao-seedance-2*', 'doubao-seedance-2-0-mini*'],
      ['doubao-seedance-2-0-mini', 'doubao-seedance-2-5', 'gpt-5']
    )
    expect(preview.get('doubao-seedance-2*')).toEqual(['doubao-seedance-2-5'])
    expect(preview.get('doubao-seedance-2-0-mini*')).toEqual([
      'doubao-seedance-2-0-mini',
    ])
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
    const row = (
      id: number,
      group: string,
      pattern: string,
      ratio: string
    ): GroupModelRatioRow => ({ id, group, pattern, ratio })
    const rows = [row(1, 'g', 'm*', '0.5'), row(2, 'g', 'm*', '0.6')]
    expect(
      validateGroupModelRatioRow(row(3, 'g', 'model', '0.5'), rows)
    ).toBeNull()
    expect(
      validateGroupModelRatioRow(row(3, 'g', 'p*', '100'), rows)
    ).toBeNull()
    expect(validateGroupModelRatioRow(rows[1], rows)).toBe('duplicate')
    expect(validateGroupModelRatioRow(row(3, '', 'm', '1'), rows)).toBe('group')
    expect(validateGroupModelRatioRow(row(3, 'g', '*', '1'), rows)).toBe(
      'pattern'
    )
    expect(validateGroupModelRatioRow(row(3, 'g', 'a*b', '1'), rows)).toBe(
      'pattern'
    )
    expect(validateGroupModelRatioRow(row(3, 'g', 'm', '0'), rows)).toBe(
      'ratio'
    )
    expect(validateGroupModelRatioRow(row(3, 'g', 'm', '100.5'), rows)).toBe(
      'ratio'
    )
    expect(validateGroupModelRatioRow(row(3, 'g', 'm', ''), rows)).toBe('ratio')
  })
})

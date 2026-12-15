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

/** Upper bound enforced by the server (ratio_setting.MaxGroupModelRatio). */
export const MAX_GROUP_MODEL_RATIO = 100

export type GroupModelRatioRow = {
  id: number
  group: string
  pattern: string
  ratio: string
}

/** {group: {model name or "prefix*": ratio}} as stored in GroupModelRatio. */
export type GroupModelRatios = Record<string, Record<string, number>>

export function parseGroupModelRatios(raw: string): GroupModelRatios {
  if (!raw.trim()) return {}
  try {
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {}
    }
    const result: GroupModelRatios = {}
    for (const [group, rules] of Object.entries(parsed)) {
      if (!rules || typeof rules !== 'object' || Array.isArray(rules)) continue
      const groupRules: Record<string, number> = {}
      for (const [pattern, ratio] of Object.entries(rules)) {
        if (typeof ratio === 'number' && Number.isFinite(ratio)) {
          groupRules[pattern] = ratio
        }
      }
      result[group] = groupRules
    }
    return result
  } catch {
    return {}
  }
}

export function ratiosToRows(ratios: GroupModelRatios): GroupModelRatioRow[] {
  const rows: GroupModelRatioRow[] = []
  for (const group of Object.keys(ratios).sort()) {
    for (const pattern of Object.keys(ratios[group]).sort()) {
      rows.push({
        id: rows.length + 1,
        group,
        pattern,
        ratio: String(ratios[group][pattern]),
      })
    }
  }
  return rows
}

export function rowsToRatios(rows: GroupModelRatioRow[]): GroupModelRatios {
  const result: GroupModelRatios = {}
  for (const row of rows) {
    const group = row.group.trim()
    const pattern = row.pattern.trim()
    const ratio = Number(row.ratio)
    if (!group || !pattern || !Number.isFinite(ratio)) continue
    result[group] ??= {}
    result[group][pattern] = ratio
  }
  return result
}

/**
 * The rule that applies to modelName within one group, mirroring the server:
 * an exact name wins, otherwise the longest matching "prefix*" rule.
 */
export function matchGroupModelRule(
  patterns: string[],
  modelName: string
): string | null {
  if (!modelName) return null
  if (patterns.includes(modelName)) return modelName
  let best: string | null = null
  let bestLength = -1
  for (const pattern of patterns) {
    if (!pattern.endsWith('*')) continue
    const prefix = pattern.slice(0, -1)
    if (modelName.startsWith(prefix) && prefix.length > bestLength) {
      best = pattern
      bestLength = prefix.length
    }
  }
  return best
}

/** Same ratio bounds as the server; returns false for empty input. */
export function isValidGroupModelRatio(value: string): boolean {
  if (value.trim() === '') return false
  const ratio = Number(value)
  return Number.isFinite(ratio) && ratio > 0 && ratio <= MAX_GROUP_MODEL_RATIO
}

/** A model name, or a prefix whose only * is the last character. */
export function isValidGroupModelPattern(value: string): boolean {
  const pattern = value.trim()
  const name = pattern.endsWith('*') ? pattern.slice(0, -1) : pattern
  return name.trim() !== '' && !name.includes('*')
}

export type GroupModelRatioChange = {
  group: string
  pattern: string
  before?: number
  after?: number
}

export type GroupModelRatioDiff = {
  added: GroupModelRatioChange[]
  changed: GroupModelRatioChange[]
  removed: GroupModelRatioChange[]
}

/** What saving `next` changes compared with the stored `saved` rules. */
export function diffGroupModelRatios(
  saved: GroupModelRatios,
  next: GroupModelRatios
): GroupModelRatioDiff {
  const diff: GroupModelRatioDiff = { added: [], changed: [], removed: [] }
  const groups = new Set([...Object.keys(saved), ...Object.keys(next)])
  for (const group of [...groups].sort()) {
    const before = saved[group] ?? {}
    const after = next[group] ?? {}
    const patterns = new Set([...Object.keys(before), ...Object.keys(after)])
    for (const pattern of [...patterns].sort()) {
      const from = before[pattern]
      const to = after[pattern]
      if (from === undefined && to !== undefined) {
        diff.added.push({ group, pattern, after: to })
      } else if (from !== undefined && to === undefined) {
        diff.removed.push({ group, pattern, before: from })
      } else if (from !== to) {
        diff.changed.push({ group, pattern, before: from, after: to })
      }
    }
  }
  return diff
}

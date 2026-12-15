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

export type GroupModelRatioRowError =
  | 'group'
  | 'pattern'
  | 'duplicate'
  | 'ratio'
  | null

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

/** Same checks as the server (ratio_setting.CheckGroupModelRatio). */
export function validateGroupModelRatioRow(
  row: GroupModelRatioRow,
  rows: GroupModelRatioRow[]
): GroupModelRatioRowError {
  if (!row.group.trim()) return 'group'
  const pattern = row.pattern.trim()
  const name = pattern.endsWith('*') ? pattern.slice(0, -1) : pattern
  if (!name.trim() || name.includes('*')) return 'pattern'
  const duplicate = rows.some(
    (other) =>
      other.id !== row.id &&
      other.group.trim() === row.group.trim() &&
      other.pattern.trim() === pattern
  )
  if (duplicate) return 'duplicate'
  if (row.ratio.trim() === '') return 'ratio'
  const ratio = Number(row.ratio)
  if (!Number.isFinite(ratio) || ratio <= 0 || ratio > MAX_GROUP_MODEL_RATIO) {
    return 'ratio'
  }
  return null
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

/** Models (from the given list) that each rule of a group actually applies to. */
export function previewGroupModelRules(
  patterns: string[],
  models: string[]
): Map<string, string[]> {
  const preview = new Map<string, string[]>(patterns.map((p) => [p, []]))
  for (const model of models) {
    const rule = matchGroupModelRule(patterns, model)
    if (rule) preview.get(rule)?.push(model)
  }
  return preview
}

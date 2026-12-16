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
import {
  isValidGroupModelRatio,
  matchGroupModelRule,
} from './group-model-ratio'

/** One stored rule; model '' is the user's ratio for the whole group. */
export type UserGroupRatioRule = { group: string; model: string; ratio: number }

export type UserGroupRatioUser = {
  user_id: number
  username: string
  user_group: string
  rules: UserGroupRatioRule[]
}

/** Editor state of one user: ratios are drafts, '' means not set. */
export type UserGroupRatioDraft = {
  user_id: number
  username: string
  user_group: string
  /** Groups shown under the user, in display order. */
  groups: string[]
  /** `${group}\u0000${model}` → draft ratio. */
  ratios: Record<string, string>
}

export function ruleKey(group: string, model: string): string {
  return `${group}\u0000${model}`
}

export function toDraft(user: UserGroupRatioUser): UserGroupRatioDraft {
  const groups: string[] = []
  const ratios: Record<string, string> = {}
  for (const rule of user.rules) {
    if (!groups.includes(rule.group)) groups.push(rule.group)
    ratios[ruleKey(rule.group, rule.model)] = String(rule.ratio)
  }
  return {
    user_id: user.user_id,
    username: user.username,
    user_group: user.user_group,
    groups,
    ratios,
  }
}

/** The rules a draft saves: blank ratios are left out. */
export function draftRules(draft: UserGroupRatioDraft): UserGroupRatioRule[] {
  const rules: UserGroupRatioRule[] = []
  for (const [key, value] of Object.entries(draft.ratios)) {
    if (value.trim() === '') continue
    const [group, model] = key.split('\u0000')
    if (!draft.groups.includes(group)) continue
    rules.push({ group, model, ratio: Number(value) })
  }
  return rules.sort((a, b) =>
    a.group === b.group
      ? a.model.localeCompare(b.model)
      : a.group.localeCompare(b.group)
  )
}

export function draftIsValid(draft: UserGroupRatioDraft): boolean {
  return Object.entries(draft.ratios).every(([key, value]) => {
    const [group] = key.split('\u0000')
    if (!draft.groups.includes(group)) return true
    return value.trim() === '' || isValidGroupModelRatio(value)
  })
}

/** Users whose saved rules differ from the saved state (removed users included). */
export function changedUsers(
  saved: UserGroupRatioDraft[],
  current: UserGroupRatioDraft[]
): { user_id: number; rules: UserGroupRatioRule[] }[] {
  const savedById = new Map(saved.map((d) => [d.user_id, d]))
  const changes: { user_id: number; rules: UserGroupRatioRule[] }[] = []
  for (const draft of current) {
    const before = savedById.get(draft.user_id)
    const rules = draftRules(draft)
    if (
      !before ||
      JSON.stringify(draftRules(before)) !== JSON.stringify(rules)
    ) {
      if (!before && rules.length === 0) continue
      changes.push({ user_id: draft.user_id, rules })
    }
  }
  const currentIds = new Set(current.map((d) => d.user_id))
  for (const before of saved) {
    if (!currentIds.has(before.user_id) && draftRules(before).length > 0) {
      changes.push({ user_id: before.user_id, rules: [] })
    }
  }
  return changes
}

export type GroupRatioConfig = {
  groupRatio: Record<string, number>
  /** GroupGroupRatio: user group → using group → ratio. */
  special: Record<string, Record<string, number>>
  /** GroupModelRatio: using group → model or prefix* → ratio. */
  groupModel: Record<string, Record<string, number>>
}

/**
 * The ratio a user pays without per-user rules, mirroring the server's
 * ratio_setting.ResolveGroupRatio.
 */
export function baseGroupRatio(
  config: GroupRatioConfig,
  userGroup: string,
  group: string,
  model: string
): number {
  const fallback = config.groupRatio[group]
  const defaultRatio =
    typeof fallback === 'number' && Number.isFinite(fallback) ? fallback : 1
  const special = config.special[userGroup]?.[group]
  const rules = config.groupModel[group] ?? {}
  const pattern = model ? matchGroupModelRule(Object.keys(rules), model) : null
  if (pattern === null) {
    return typeof special === 'number' ? special : defaultRatio
  }
  const modelRatio = rules[pattern]
  if (typeof special !== 'number') return modelRatio
  if (defaultRatio <= 0) return special
  return Math.round(((modelRatio * special) / defaultRatio) * 1e12) / 1e12
}

/**
 * The ratio a user pays with their draft rules: user + group + model, then
 * user + group, then the group rules.
 */
export function effectiveUserRatio(
  config: GroupRatioConfig,
  draft: UserGroupRatioDraft,
  group: string,
  model: string
): number {
  const own = draft.ratios[ruleKey(group, model)]
  if (model && own !== undefined && isValidGroupModelRatio(own)) {
    return Number(own)
  }
  const groupLevel = draft.ratios[ruleKey(group, '')]
  if (groupLevel !== undefined && isValidGroupModelRatio(groupLevel)) {
    return Number(groupLevel)
  }
  return baseGroupRatio(config, draft.user_group, group, model)
}

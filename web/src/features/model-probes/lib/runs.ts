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
import type { ProbeRun, ProbeRunStatus, ProbeTarget } from '../types'

export type TargetResult = {
  target: ProbeTarget
  /** Most recent run of this target, if any. */
  latest?: ProbeRun
  /** Most recent finished run, shown while a newer one is still running. */
  finished?: ProbeRun
  /** One status per hour for the last 24 hours, oldest first. */
  hourly: ProbeRunStatus[]
  /** The run behind each hourly cell, if any. */
  hourlyRuns: (ProbeRun | undefined)[]
}

const HOURS = 24

/**
 * Pairs each target with its latest run and an hourly strip. Runs must be
 * newest first, as the API returns them; within an hour the newest run wins.
 */
export function summarizeTargets(
  targets: ProbeTarget[],
  runs: ProbeRun[],
  now: Date
): TargetResult[] {
  const currentHour = new Date(now)
  currentHour.setMinutes(0, 0, 0)
  const firstHour = currentHour.getTime() / 1000 - (HOURS - 1) * 3600

  return targets.map((target) => {
    const own = runs.filter((run) => run.target_id === target.id)
    const hourly: ProbeRunStatus[] = Array.from({ length: HOURS }, () => 'idle')
    const hourlyRuns: (ProbeRun | undefined)[] = Array.from(
      { length: HOURS },
      () => undefined
    )
    for (const run of own) {
      const cell = Math.floor((run.round_at - firstHour) / 3600)
      if (cell < 0 || cell >= HOURS || hourly[cell] !== 'idle') continue
      hourly[cell] = run.status
      hourlyRuns[cell] = run
    }
    return {
      target,
      latest: own[0],
      finished: own.find((run) => run.status !== 'running'),
      hourly,
      hourlyRuns,
    }
  })
}

/** Quota units per yuan, matching the site's billing. */
export const QUOTA_PER_YUAN = 500000

/** Targets with the newest results first; targets never run keep their order at the end. */
export function sortByLatestResult(results: TargetResult[]): TargetResult[] {
  return results
    .map((result, index) => ({ result, index }))
    .sort((a, b) => {
      const left = a.result.latest
      const right = b.result.latest
      if (left && right) {
        return right.round_at - left.round_at || right.id - left.id
      }
      if (left) return -1
      if (right) return 1
      return a.index - b.index
    })
    .map((entry) => entry.result)
}

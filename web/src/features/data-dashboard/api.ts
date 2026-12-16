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
import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'

import type {
  DashboardData,
  DashboardQuery,
  FailureData,
  FailureDim,
  PerfCategory,
  UserPerf,
} from './types'

interface ApiResponse<T> {
  success: boolean
  message?: string
  data?: T
}

function rangeParams(query: DashboardQuery) {
  return {
    start_timestamp: query.startTimestamp,
    end_timestamp: query.endTimestamp,
    tz_offset: query.tzOffset,
  }
}

/**
 * The signed-in user's dashboard; administrators may pass a user id, or 0 for
 * the whole site.
 */
export async function getDashboard(
  query: DashboardQuery,
  userId?: number
): Promise<DashboardData | undefined> {
  const res =
    userId === undefined
      ? await api.get<ApiResponse<DashboardData>>('/api/data/self/dashboard', {
          params: rangeParams(query),
        })
      : await api.get<ApiResponse<DashboardData>>('/api/data/dashboard', {
          params: { ...rangeParams(query), user_id: userId || undefined },
        })
  if (!res.data.success) throw new Error(res.data.message || 'Failed')
  return res.data.data
}

/**
 * Call performance of the signed-in user; administrators may pass a user id,
 * or 0 for the whole site.
 */
export async function getUserPerf(
  query: DashboardQuery,
  category: PerfCategory,
  userId?: number
): Promise<UserPerf | undefined> {
  const params = { ...rangeParams(query), category }
  const res =
    userId === undefined
      ? await api.get<ApiResponse<UserPerf>>('/api/data/self/perf', { params })
      : await api.get<ApiResponse<UserPerf>>('/api/data/perf', {
          params: { ...params, user_id: userId || undefined },
        })
  if (!res.data.success) throw new Error(res.data.message || 'Failed')
  return res.data.data
}

/**
 * Failed calls and refunds, grouped by dim; the signed-in user's, or for
 * administrators the whole site's (0) or one user's.
 */
export async function getFailures(
  query: DashboardQuery,
  dim: FailureDim,
  userId?: number
): Promise<FailureData | undefined> {
  const params = { ...rangeParams(query), dim }
  const res =
    userId === undefined
      ? await api.get<ApiResponse<FailureData>>('/api/data/self/failures', {
          params,
        })
      : await api.get<ApiResponse<FailureData>>('/api/data/failures', {
          params: { ...params, user_id: userId || undefined },
        })
  if (!res.data.success) throw new Error(res.data.message || 'Failed')
  return res.data.data
}

/** Failed calls and refunds for the dashboard's range and viewer. */
export function useFailures(
  query: DashboardQuery,
  dim: FailureDim,
  userId?: number
) {
  return useQuery({
    queryKey: ['data-dashboard', 'failures', query, dim, userId],
    queryFn: () => getFailures(query, dim, userId),
  })
}

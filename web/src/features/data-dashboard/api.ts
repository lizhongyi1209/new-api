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
import { api } from '@/lib/api'

import type {
  ChannelPerf,
  DashboardData,
  DashboardQuery,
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

/** The signed-in user's dashboard, or the whole site's (administrators). */
export async function getDashboard(
  query: DashboardQuery,
  siteWide: boolean
): Promise<DashboardData | undefined> {
  const res = await api.get<ApiResponse<DashboardData>>(
    siteWide ? '/api/data/dashboard' : '/api/data/self/dashboard',
    { params: rangeParams(query) }
  )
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

/** Call performance per channel (administrators). */
export async function getChannelPerf(
  query: DashboardQuery
): Promise<ChannelPerf[]> {
  const res = await api.get<ApiResponse<ChannelPerf[]>>(
    '/api/data/perf/channels',
    { params: rangeParams(query) }
  )
  if (!res.data.success) throw new Error(res.data.message || 'Failed')
  return res.data.data ?? []
}

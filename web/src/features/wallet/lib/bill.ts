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
import { formatQuotaWithCurrency } from '@/lib/currency'

import type { BillDay, BillModelUsage, UserBill } from '../types'

export const BILL_RANGE_DAYS = [7, 14, 30] as const
export type BillRangeDays = (typeof BILL_RANGE_DAYS)[number]

export interface BillDayTotal {
  date: string
  count: number
  quota: number
  /** Models with a net charge, most expensive first */
  models: BillModelUsage[]
}

function localDateKey(date: Date): string {
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${date.getFullYear()}-${month}-${day}`
}

/** The last `days` local days ending today, and the request window for them. */
export function getBillRange(days: number, now = new Date()) {
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  start.setDate(start.getDate() - (days - 1))
  const dates: string[] = []
  for (let i = 0; i < days; i++) {
    const date = new Date(start)
    date.setDate(start.getDate() + i)
    dates.push(localDateKey(date))
  }
  return {
    dates,
    startTimestamp: Math.floor(start.getTime() / 1000),
    endTimestamp: Math.floor(now.getTime() / 1000),
    tzOffset: -now.getTimezoneOffset(),
  }
}

/**
 * One entry per requested date, empty days included. Fully refunded models
 * are left out so a day only lists what the user actually paid for.
 */
export function buildBillDays(
  bill: UserBill | undefined,
  dates: string[]
): BillDayTotal[] {
  const byDate = new Map<string, BillDay>()
  for (const day of bill?.days ?? []) byDate.set(day.date, day)
  return dates.map((date) => {
    const models = (byDate.get(date)?.models ?? []).filter(
      (model) => model.quota > 0
    )
    return {
      date,
      models,
      count: models.reduce((sum, model) => sum + model.count, 0),
      quota: models.reduce((sum, model) => sum + model.quota, 0),
    }
  })
}

/** Exact amount in the configured display currency, never abbreviated. */
export function formatBillAmount(quota: number): string {
  return formatQuotaWithCurrency(quota, {
    digitsLarge: 2,
    digitsSmall: 4,
    abbreviate: false,
  })
}

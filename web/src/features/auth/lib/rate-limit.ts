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
import axios from 'axios'
import { useEffect, useState } from 'react'

// The server's critical rate limit (CRITICAL_RATE_LIMIT_DURATION) is 20
// minutes; it is the wait when a 429 carries no Retry-After header.
const DEFAULT_RETRY_AFTER_SECONDS = 20 * 60

/** Seconds to wait when the error is a 429 rate limit, otherwise null. */
export function rateLimitRetryAfterSeconds(error: unknown): number | null {
  if (!axios.isAxiosError(error) || error.response?.status !== 429) return null
  const header = Number(error.response.headers?.['retry-after'])
  return Number.isFinite(header) && header > 0
    ? Math.ceil(header)
    : DEFAULT_RETRY_AFTER_SECONDS
}

/** Whole seconds left until `retryAt` (ms epoch), ticking every second. */
export function useRetryCountdown(retryAt: number): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (retryAt <= Date.now()) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [retryAt])
  return Math.max(0, Math.ceil((retryAt - now) / 1000))
}

/** mm:ss */
export function formatCountdown(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
}

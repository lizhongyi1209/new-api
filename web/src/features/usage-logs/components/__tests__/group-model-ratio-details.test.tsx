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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { DetailsDialog } from '../dialogs/details-dialog'

afterEach(cleanup)

function renderLog(other: LogOtherData) {
  const log: UsageLog = {
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 2,
    content: '',
    username: 'user',
    token_name: 'token',
    model_name: 'doubao-seedance-2-0-mini',
    quota: 5000,
    prompt_tokens: 0,
    completion_tokens: 0,
    use_time: 0,
    is_stream: false,
    channel: 1,
    channel_name: '',
    token_id: 1,
    group: 'seedance',
    ip: '',
    other: JSON.stringify(other),
    request_id: 'req-1',
    upstream_request_id: '',
  }
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  render(
    <QueryClientProvider client={queryClient}>
      <DetailsDialog
        log={log}
        isAdmin={false}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

function rowValue(label: string): string | null {
  return screen.getByText(label).nextElementSibling?.textContent ?? null
}

test('log details show the group default and per-model ratio before the billed ratio', () => {
  renderLog({
    model_price: 0.01,
    group_ratio: 0.4,
    group_default_ratio: 0.7,
    group_model_ratio: 0.4,
  })
  expect(rowValue('Group default ratio')).toBe('0.7000x')
  expect(rowValue('Model ratio in group')).toBe('0.4000x')
  expect(rowValue('Group Ratio')).toBe('0.4000x')
})

test('logs without a per-model ratio show only the group ratio', () => {
  renderLog({ model_price: 0.01, group_ratio: 0.7 })
  expect(screen.queryByText('Group default ratio')).toBeNull()
  expect(screen.queryByText('Model ratio in group')).toBeNull()
  expect(rowValue('Group Ratio')).toBe('0.7000x')
})

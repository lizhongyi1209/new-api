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
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { UserGroupRatioSettings } from '../user-group-ratio-settings'

const posts: unknown[] = []

vi.mock('@/lib/api', () => ({
  api: {
    get: vi.fn(async (url: string) => {
      if (url === '/api/option/user_group_ratio') {
        return {
          data: {
            success: true,
            data: [
              {
                user_id: 229,
                username: 'qinxiaofeng',
                user_group: 'vip-qyjc-self',
                rules: [
                  { group: 'deepseek-hs', model: '', ratio: 0.4 },
                  {
                    group: 'deepseek-hs',
                    model: 'deepseek-v4.1-flash-1214',
                    ratio: 0.5,
                  },
                ],
              },
            ],
          },
        }
      }
      if (url === '/api/group/models') {
        return {
          data: {
            success: true,
            data: {
              'deepseek-hs': [
                'DeepSeek-V4.1-Flash-1017',
                'deepseek-v4.1-flash-1214',
              ],
            },
          },
        }
      }
      return { data: { success: true, data: [] } }
    }),
    post: vi.fn(async (_url: string, body: unknown) => {
      posts.push(body)
      return {
        data: {
          success: true,
          data: {
            rows: [
              {
                user_id: 229,
                username: 'qinxiaofeng',
                group: 'deepseek-hs',
                model: 'deepseek-v4.1-flash-1214',
                kind: 'changed',
                old_ratio: 0.5,
                new_ratio: 0.6,
                quota_7d: 0,
                estimated_quota_7d: 0,
                has_usage: false,
              },
            ],
            quota_7d: 0,
            estimated_quota_7d: 0,
          },
        },
      }
    }),
    put: vi.fn(),
  },
}))

vi.mock('@/features/pricing/hooks/use-pricing-data', () => ({
  usePricingData: () => ({ priceRate: 1, usdExchangeRate: 1 }),
}))

afterEach(() => {
  cleanup()
  posts.length = 0
})

function renderEditor() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <UserGroupRatioSettings
        groupRatio='{"default":1,"deepseek-hs":0.8}'
        groupGroupRatio='{"vip-qyjc-self":{"deepseek-hs":0.4}}'
        groupModelRatio='{}'
      />
    </QueryClientProvider>
  )
}

test('saved rules render as user → group → model rows', async () => {
  renderEditor()
  expect(await screen.findByText('qinxiaofeng')).toBeVisible()
  expect(screen.getByText('deepseek-hs')).toBeVisible()
  expect(screen.queryByText('Follows the group')).toBeNull()
  fireEvent.click(screen.getByText('Show 1 models that follow the group'))
  expect(screen.getByText('Follows the group')).toBeVisible()
  expect(
    screen.getByLabelText('Ratio: qinxiaofeng · deepseek-v4.1-flash-1214')
  ).toHaveValue(0.5)
  expect(screen.getByLabelText('Ratio: qinxiaofeng · deepseek-hs')).toHaveValue(
    0.4
  )
  expect(
    screen.getByText(
      'Change a ratio and the estimated charge change appears here.'
    )
  ).toBeVisible()
})

test('editing a ratio sends only that user to the preview and shows the estimate', async () => {
  renderEditor()
  const input = await screen.findByLabelText(
    'Ratio: qinxiaofeng · deepseek-v4.1-flash-1214'
  )
  fireEvent.change(input, { target: { value: '0.6' } })
  expect(screen.getByText('1 users with unsaved changes')).toBeVisible()
  await waitFor(() => expect(posts).toHaveLength(1), { timeout: 2000 })
  expect(posts[0]).toEqual({
    users: [
      {
        user_id: 229,
        rules: [
          { group: 'deepseek-hs', model: '', ratio: 0.4 },
          {
            group: 'deepseek-hs',
            model: 'deepseek-v4.1-flash-1214',
            ratio: 0.6,
          },
        ],
      },
    ],
  })
  const table = await screen.findByRole('table')
  expect(within(table).getByText('No usage in the last 7 days')).toBeVisible()
})

test('an invalid ratio blocks the preview', async () => {
  renderEditor()
  const input = await screen.findByLabelText('Ratio: qinxiaofeng · deepseek-hs')
  fireEvent.change(input, { target: { value: '0' } })
  expect(
    await screen.findAllByText('Fix the highlighted rules before saving')
  ).not.toHaveLength(0)
  expect(posts).toHaveLength(0)
})

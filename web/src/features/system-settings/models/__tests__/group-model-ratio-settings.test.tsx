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
  within,
} from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'

import { GroupModelRatioSettings } from '../group-model-ratio-settings'

afterEach(cleanup)

function renderEditor(defaultValue: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(
    ['group-models'],
    {
      seedance: [
        'doubao-seedance-2-0',
        'doubao-seedance-2-0-fast',
        'doubao-seedance-2-0-mini',
        'doubao-seedance-2-5',
      ],
    },
    { updatedAt: Date.now() + 60_000 }
  )
  render(
    <QueryClientProvider client={queryClient}>
      <GroupModelRatioSettings
        defaultValue={defaultValue}
        groupRatio='{"seedance":0.9,"default":1}'
      />
    </QueryClientProvider>
  )
}

test('saved rules render as a group with one row per model', () => {
  renderEditor('{"seedance":{"doubao-seedance-2-0-mini":0.4}}')
  expect(screen.getByText('seedance')).toBeVisible()
  expect(screen.getByText('doubao-seedance-2-0-mini')).toBeVisible()
  expect(screen.getByText('40% of list price')).toBeVisible()
  expect(screen.getByText('-56% vs group ratio')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Review and save' })).toBeDisabled()
})

test('an invalid ratio is flagged on its row', () => {
  renderEditor('{"seedance":{"doubao-seedance-2-0-mini":0.4}}')
  fireEvent.change(screen.getByLabelText('Ratio: doubao-seedance-2-0-mini'), {
    target: { value: '0' },
  })
  expect(
    screen.getByText('Ratio must be greater than 0 and at most 100')
  ).toBeVisible()
  expect(screen.getByText('1 unsaved changes')).toBeVisible()
})

test('the model picker adds several models with one ratio and the summary lists them', () => {
  renderEditor('{"seedance":{"doubao-seedance-2-0-mini":0.4}}')
  fireEvent.click(screen.getByRole('button', { name: 'Add models' }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getByText('Configured 0.4x')).toBeVisible()
  fireEvent.click(within(dialog).getByText('doubao-seedance-2-5'))
  fireEvent.click(within(dialog).getByText('doubao-seedance-2-0-fast'))
  fireEvent.change(within(dialog).getByLabelText('Ratio'), {
    target: { value: '0.5' },
  })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add 2 models' }))

  expect(screen.getByText('doubao-seedance-2-5')).toBeVisible()
  expect(screen.getByText('2 unsaved changes')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }))
  const summary = screen.getByRole('alertdialog')
  expect(
    within(summary).getByText('seedance · doubao-seedance-2-0-fast → 0.5x')
  ).toBeVisible()
  expect(
    within(summary).getByText('seedance · doubao-seedance-2-5 → 0.5x')
  ).toBeVisible()
})

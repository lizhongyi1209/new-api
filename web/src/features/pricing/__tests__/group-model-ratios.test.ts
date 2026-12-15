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
import { describe, expect, test } from 'vitest'

import { getDisplayGroupRatio, modelGroupRatios } from '../lib/model-helpers'
import type { PricingModel } from '../types'

const groupRatio = { default: 1, seedance: 0.7 }

function priced(model: Partial<PricingModel>): PricingModel {
  const base = {
    model_name: 'doubao-seedance-2-0-mini',
    quota_type: 1,
    model_ratio: 0,
    completion_ratio: 1,
    model_price: 1,
    enable_groups: ['default', 'seedance'],
    ...model,
  } as PricingModel
  return { ...base, group_ratio: modelGroupRatios(groupRatio, base) }
}

describe('per-model group ratios on the model square', () => {
  test('a model without per-model ratios keeps the group ratios', () => {
    const model = priced({})
    expect(model.group_ratio).toBe(groupRatio)
    expect(getDisplayGroupRatio(model)).toBe(0.7)
    expect(getDisplayGroupRatio(model, 'seedance')).toBe(0.7)
  })

  test('a per-model ratio replaces the group ratio for that model only', () => {
    const mini = priced({ group_model_ratios: { seedance: 0.4 } })
    const other = priced({ model_name: 'doubao-seedance-2-0' })
    expect(getDisplayGroupRatio(mini, 'seedance')).toBe(0.4)
    expect(getDisplayGroupRatio(mini, 'default')).toBe(1)
    expect(getDisplayGroupRatio(mini)).toBe(0.4)
    expect(getDisplayGroupRatio(other, 'seedance')).toBe(0.7)
    expect(groupRatio).toEqual({ default: 1, seedance: 0.7 })
  })

  test('a per-model ratio above the default changes the cheapest group', () => {
    const model = priced({ group_model_ratios: { seedance: 1.2 } })
    expect(getDisplayGroupRatio(model)).toBe(1)
  })
})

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

export type GridSize = 'large' | 'medium' | 'small' | 'mini'

/** Label keys (i18n) and column classes for each card size. */
export const GRID_SIZES: {
  value: GridSize
  label: string
  className: string
}[] = [
  { value: 'large', label: 'Large', className: 'grid-cols-1 lg:grid-cols-2' },
  {
    value: 'medium',
    label: 'Medium',
    className: 'grid-cols-1 md:grid-cols-2 2xl:grid-cols-3',
  },
  {
    value: 'small',
    label: 'Small',
    className: 'grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4',
  },
  {
    value: 'mini',
    label: 'Mini',
    className: 'grid-cols-2 md:grid-cols-4 2xl:grid-cols-6',
  },
]

const STORAGE_KEY = 'model-probes.grid-size'

export function readGridSize(): GridSize {
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY)
    if (GRID_SIZES.some((size) => size.value === stored)) {
      return stored as GridSize
    }
  } catch {
    // Storage can be unavailable; fall back to the default.
  }
  return 'medium'
}

export function saveGridSize(size: GridSize): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, size)
  } catch {
    // Remembering the size is a convenience only.
  }
}

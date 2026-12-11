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
import { describe, expect, it } from 'vitest'

import { getAnnouncementKey, toSiteAnnouncements } from '../use-site-announcements'

describe('toSiteAnnouncements', () => {
  it('orders announcements newest first', () => {
    const items = toSiteAnnouncements([
      { id: 1, content: 'old', publishDate: '2026-12-01T08:00:00Z' },
      { id: 3, content: 'undated' },
      { id: 2, content: 'new', publishDate: '2026-12-10T08:00:00Z' },
    ])
    expect(items.map((item) => item.content)).toEqual(['new', 'old', 'undated'])
  })

  it('keeps the read keys the old notification bell stored', () => {
    // Read marks saved before the move must still count as read.
    expect(getAnnouncementKey({ id: 7, content: 'x' })).toBe('id:7')
    const withoutId = { content: 'Maintenance', publishDate: '2026-12-01' }
    expect(getAnnouncementKey(withoutId)).toBe(
      getAnnouncementKey({ ...withoutId, content: ' Maintenance ' })
    )
    expect(getAnnouncementKey(withoutId)).not.toBe(
      getAnnouncementKey({ ...withoutId, content: 'Maintenance tonight' })
    )
  })
})

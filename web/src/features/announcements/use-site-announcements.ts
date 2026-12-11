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
import { useMemo } from 'react'

import { useStatus } from '@/hooks/use-status'
import { useNotificationStore } from '@/stores/notification-store'

export type SiteAnnouncement = {
  key: string
  type?: string
  content: string
  extra?: string
  publishDate?: string
}

function hashString(input: string): string {
  let hash = 0
  for (let i = 0; i < input.length; i += 1) {
    hash = (hash << 5) - hash + input.charCodeAt(i)
    hash |= 0
  }
  return hash.toString(36)
}

/**
 * A stable read-tracking key for one announcement: the backend id when it has
 * one, otherwise a hash of its content so an edited announcement counts as new.
 * The format matches the keys the old notification bell stored, so earlier
 * "read" marks carry over.
 */
export function getAnnouncementKey(item: Record<string, unknown>): string {
  if (item.id !== undefined && item.id !== null) return `id:${item.id}`
  const fingerprint = JSON.stringify({
    publishDate: (item.publishDate as string) || '',
    content: ((item.content as string) || '').trim(),
    extra: ((item.extra as string) || '').trim(),
    type: (item.type as string) || '',
    title: ((item.title as string) || '').trim(),
    link: ((item.link as string) || '').trim(),
  })
  return `hash:${hashString(fingerprint)}`
}

/**
 * Normalizes the timeline announcements configured by the administrator,
 * newest first.
 */
export function toSiteAnnouncements(
  raw: Record<string, unknown>[]
): SiteAnnouncement[] {
  const items = raw.map((item) => ({
    key: getAnnouncementKey(item),
    type: (item.type as string) || undefined,
    content: ((item.content as string) || '').trim(),
    extra: ((item.extra as string) || '').trim() || undefined,
    publishDate: (item.publishDate as string) || undefined,
  }))
  const time = (item: SiteAnnouncement) => {
    const value = item.publishDate ? new Date(item.publishDate).getTime() : 0
    return Number.isNaN(value) ? 0 : value
  }
  return [...items].sort((a, b) => time(b) - time(a))
}

/**
 * Site announcements with their read state. Read marks live in this browser.
 */
export function useSiteAnnouncements() {
  const { status, loading } = useStatus()
  const readKeys = useNotificationStore((s) => s.readAnnouncementKeys)
  const markAnnouncementsRead = useNotificationStore(
    (s) => s.markAnnouncementsRead
  )

  const enabled = status?.announcements_enabled ?? false
  const announcements = useMemo(
    () =>
      enabled
        ? toSiteAnnouncements(
            (status?.announcements || []) as Record<string, unknown>[]
          )
        : [],
    [enabled, status?.announcements]
  )
  const unread = useMemo(() => {
    const read = new Set(readKeys)
    return announcements.filter((item) => !read.has(item.key))
  }, [announcements, readKeys])

  return {
    announcements,
    unread,
    loading,
    markRead: (items: SiteAnnouncement[]) =>
      markAnnouncementsRead(items.map((item) => item.key)),
  }
}

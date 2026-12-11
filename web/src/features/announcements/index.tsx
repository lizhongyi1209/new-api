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
import { Megaphone } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'

import { AnnouncementTimeline } from './components/announcement-timeline'
import { useSiteAnnouncements } from './use-site-announcements'

/**
 * Site announcements page. Opening it marks every announcement read, while
 * the entries that were unread on arrival keep their "New" marker.
 */
export function SiteAnnouncements() {
  const { t } = useTranslation()
  const { announcements, unread, loading, markRead } = useSiteAnnouncements()
  const [newOnArrival, setNewOnArrival] = useState<Set<string> | null>(null)

  useEffect(() => {
    if (loading || newOnArrival) return
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setNewOnArrival(new Set(unread.map((item) => item.key)))
    if (unread.length > 0) markRead(unread)
  }, [loading, newOnArrival, unread, markRead])

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Site Announcements')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        {announcements.length === 0 ? (
          <Empty className='min-h-64 border'>
            <EmptyHeader>
              <EmptyMedia variant='icon'>
                <Megaphone />
              </EmptyMedia>
              <EmptyTitle>
                {loading ? t('Loading...') : t('No site announcements yet')}
              </EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <div className='w-full py-2'>
            <AnnouncementTimeline
              announcements={announcements}
              unreadKeys={newOnArrival ?? undefined}
            />
          </div>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

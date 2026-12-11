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
import { Link, useLocation } from '@tanstack/react-router'
import { Megaphone } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { ScrollArea } from '@/components/ui/scroll-area'

import { useSiteAnnouncements } from '../use-site-announcements'
import { AnnouncementTimeline } from './announcement-timeline'

// Closing without marking read hides the popup for the rest of this browser
// session; a newer announcement brings it back.
const DISMISSED_KEY = 'site-announcement-dismissed'
const MAX_SHOWN = 3

function readDismissedKey(): string | null {
  try {
    return sessionStorage.getItem(DISMISSED_KEY)
  } catch {
    return null
  }
}

/**
 * Shows unread site announcements once when the user arrives.
 */
export function AnnouncementPopup() {
  const { t } = useTranslation()
  const { unread, markRead } = useSiteAnnouncements()
  const pathname = useLocation({ select: (location) => location.pathname })
  const [dismissedKey, setDismissedKey] = useState(readDismissedKey)

  const newestKey = unread[0]?.key
  const open =
    !!newestKey &&
    newestKey !== dismissedKey &&
    !pathname.startsWith('/announcements')
  const shown = unread.slice(0, MAX_SHOWN)
  const hiddenCount = unread.length - shown.length

  const close = () => {
    if (!newestKey) return
    try {
      sessionStorage.setItem(DISMISSED_KEY, newestKey)
    } catch {
      // Without session storage the popup simply closes for this page view.
    }
    setDismissedKey(newestKey)
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) close()
      }}
      title={
        <span className='flex items-center gap-2'>
          <Megaphone className='size-4' />
          {t('Site Announcements')}
        </span>
      }
      description={t('{{count}} new announcement(s)', {
        count: unread.length,
      })}
      contentClassName='sm:max-w-lg'
      footer={
        <>
          <Button variant='outline' onClick={close}>
            {t('Close')}
          </Button>
          <Button onClick={() => markRead(unread)}>{t('Mark as read')}</Button>
        </>
      }
    >
      <ScrollArea className='max-h-[min(55vh,26rem)] pr-3'>
        <AnnouncementTimeline
          announcements={shown}
          unreadKeys={new Set(shown.map((item) => item.key))}
        />
      </ScrollArea>
      {hiddenCount > 0 && (
        <Link
          to='/announcements'
          onClick={close}
          className='text-primary mt-2 inline-block text-sm hover:underline'
        >
          {t('View {{count}} more', { count: hiddenCount })}
        </Link>
      )}
    </Dialog>
  )
}

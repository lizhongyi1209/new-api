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
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'

import { RichContent } from '@/components/rich-content'
import { getAnnouncementColorClass } from '@/lib/colors'
import { formatDateTimeObject } from '@/lib/time'
import { cn } from '@/lib/utils'

import type { SiteAnnouncement } from '../use-site-announcements'

function getRelativeTime(publishDate: Date, t: TFunction): string {
  const diffMs = Date.now() - publishDate.getTime()
  if (Number.isNaN(diffMs) || diffMs < 0) return ''
  const minutes = Math.floor(diffMs / 60000)
  const hours = Math.floor(minutes / 60)
  const days = Math.floor(hours / 24)
  if (minutes < 1) return t('Just now')
  if (minutes < 60) {
    return minutes === 1
      ? t('1 minute ago')
      : t('{{count}} minutes ago', { count: minutes })
  }
  if (hours < 24) {
    return hours === 1
      ? t('1 hour ago')
      : t('{{count}} hours ago', { count: hours })
  }
  if (days < 30) {
    return days === 1 ? t('1 day ago') : t('{{count}} days ago', { count: days })
  }
  return ''
}

/**
 * Vertical timeline of site announcements. Unread entries carry a red
 * "New" marker.
 */
export function AnnouncementTimeline(props: {
  announcements: SiteAnnouncement[]
  unreadKeys?: Set<string>
  className?: string
}) {
  const { t } = useTranslation()
  return (
    <ol className={cn('relative', props.className)}>
      {props.announcements.map((item, index) => {
        const date = item.publishDate ? new Date(item.publishDate) : null
        const validDate = date && !Number.isNaN(date.getTime()) ? date : null
        const relative = validDate ? getRelativeTime(validDate, t) : ''
        const isUnread = props.unreadKeys?.has(item.key) ?? false
        const isLast = index === props.announcements.length - 1
        return (
          <li key={item.key} className='relative flex gap-4 pb-6 last:pb-0'>
            {!isLast && (
              <span
                aria-hidden='true'
                className='bg-border absolute top-4 left-[5px] h-full w-px'
              />
            )}
            <span
              aria-hidden='true'
              className={cn(
                'ring-background relative mt-1.5 size-3 shrink-0 rounded-full ring-4',
                getAnnouncementColorClass(item.type)
              )}
            />
            <div className='flex min-w-0 flex-1 flex-col gap-1.5'>
              <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-xs'>
                {validDate && <span>{formatDateTimeObject(validDate)}</span>}
                {relative && <span>· {relative}</span>}
                {isUnread && (
                  <span className='rounded-full bg-red-500 px-1.5 py-px text-[10px] font-medium text-white'>
                    {t('New')}
                  </span>
                )}
              </div>
              <div className='text-sm'>
                <RichContent breaks content={item.content} />
              </div>
              {item.extra && (
                <div className='text-muted-foreground text-xs'>
                  <RichContent breaks content={item.extra} />
                </div>
              )}
            </div>
          </li>
        )
      })}
    </ol>
  )
}

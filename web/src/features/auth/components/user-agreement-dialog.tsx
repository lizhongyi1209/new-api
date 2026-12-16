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
import { Dialog as DialogPrimitive } from '@base-ui/react/dialog'
import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { RichContent } from '@/components/rich-content'
import { Skeleton } from '@/components/ui/skeleton'
import { getUserAgreement } from '@/features/legal/api'
import { useMediaQuery } from '@/hooks/use-media-query'
import { isHttpUrl, isLikelyHtml } from '@/lib/content-format'
import { cn } from '@/lib/utils'

/** Share of the agreement that must be scrolled before it can be accepted. */
const READ_THRESHOLD = 0.98

type UserAgreementDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Accepting marks the agreement read; without it the dialog only shows it. */
  onAccept?: () => void
  draft?: boolean
}

/**
 * Shows the user agreement. "Agree" stays disabled until the reader scrolls
 * to the end; reading progress survives closing and reopening the dialog.
 */
export function UserAgreementDialog({
  open,
  onOpenChange,
  onAccept,
  draft = false,
}: UserAgreementDialogProps) {
  const { t } = useTranslation()
  const isDesktop = useMediaQuery('(min-width: 900px)')
  const [progress, setProgress] = useState(0)
  const scrollRef = useRef<HTMLDivElement | null>(null)
  const { data, isLoading } = useQuery({
    queryKey: ['user-agreement'],
    queryFn: getUserAgreement,
    staleTime: 10 * 60 * 1000,
    enabled: open,
  })

  const content = data?.data?.trim() ?? ''
  const isUrl = content !== '' && isHttpUrl(content)
  const read = progress >= READ_THRESHOLD

  const measure = useCallback(() => {
    const element = scrollRef.current
    if (!element || element.scrollHeight === 0) return
    const ratio = Math.min(
      1,
      (element.scrollTop + element.clientHeight) / element.scrollHeight
    )
    setProgress((current) => Math.max(current, ratio))
  }, [])

  // A document shorter than the panel counts as read once it is shown.
  useEffect(() => {
    if (!open || isLoading) return
    if (isUrl) {
      setProgress(1)
      return
    }
    const frame = window.requestAnimationFrame(measure)
    return () => window.cancelAnimationFrame(frame)
  }, [open, isLoading, isUrl, content, measure])

  let agreementBody: React.ReactNode
  if (isLoading) {
    agreementBody = (
      <div className='space-y-3 pt-5'>
        <Skeleton className='h-5 w-1/3' />
        <Skeleton className='h-4 w-full' />
        <Skeleton className='h-4 w-[92%]' />
        <Skeleton className='h-4 w-[85%]' />
      </div>
    )
  } else if (isUrl) {
    agreementBody = (
      <p className='pt-5 text-sm text-[#334155]'>
        <a
          href={content}
          target='_blank'
          rel='noopener noreferrer'
          className='text-[#2563eb] hover:underline'
        >
          {t('View document')}
        </a>
      </p>
    )
  } else {
    agreementBody = (
      <RichContent
        mode={isLikelyHtml(content) ? 'html' : 'markdown'}
        content={content}
        className='max-w-none text-[#334155] [&_h1]:mt-5 [&_h1]:mb-2 [&_h1]:text-base [&_h1]:font-bold [&_h1]:text-[#0f172a] [&_h2]:mt-5 [&_h2]:mb-1.5 [&_h2]:text-[15px] [&_h2]:font-bold [&_h2]:text-[#0f172a] [&_h3]:mt-5 [&_h3]:mb-1.5 [&_h3]:text-[15px] [&_h3]:font-bold [&_h3]:text-[#0f172a] [&_li]:text-[13.5px] [&_li]:leading-[1.75] [&_p]:mt-0 [&_p]:mb-2 [&_p]:text-[13.5px] [&_p]:leading-[1.75] [&_p]:text-[#334155]'
      />
    )
  }

  const footerHint = read
    ? t('Finished reading')
    : t('Scroll to the end to enable "Agree"')

  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Backdrop className='data-open:animate-in data-open:fade-in-0 data-closed:animate-out data-closed:fade-out-0 fixed inset-0 z-50 bg-[rgba(15,23,42,.55)] duration-150' />
        <DialogPrimitive.Popup
          className={cn(
            'fixed z-50 flex flex-col overflow-hidden bg-white text-[#0f172a] outline-none',
            isDesktop
              ? 'data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 top-1/2 left-1/2 h-[min(740px,calc(100dvh-2rem))] w-[min(640px,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl shadow-[0_24px_64px_rgba(15,23,42,.3)]'
              : 'data-open:animate-in data-open:slide-in-from-bottom inset-x-0 top-16 bottom-0 rounded-t-[20px]'
          )}
          style={{
            fontFamily:
              "'Inter Variable', Inter, 'Noto Sans SC', 'PingFang SC', 'Microsoft YaHei', system-ui, sans-serif",
          }}
        >
          {!isDesktop && (
            <div className='flex justify-center pt-2'>
              <div className='h-1 w-10 rounded-sm bg-[#cbd5e1]' />
            </div>
          )}
          <div
            className={cn(
              'flex justify-between gap-3',
              isDesktop
                ? 'items-center px-6 py-[18px]'
                : 'items-start px-5 pt-3 pb-2.5'
            )}
          >
            <div
              className={cn(
                'flex',
                isDesktop ? 'items-baseline gap-2.5' : 'flex-col gap-[3px]'
              )}
            >
              <DialogPrimitive.Title
                className={cn(
                  'm-0 font-bold',
                  isDesktop ? 'text-lg' : 'text-[17px]'
                )}
              >
                {t('User Agreement')}
              </DialogPrimitive.Title>
              {draft && (
                <span className='text-xs text-[#b45309]'>
                  {t('Draft · pending legal review')}
                </span>
              )}
            </div>
            <DialogPrimitive.Close
              aria-label={t('Close')}
              className='flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-lg border-0 bg-[#f1f5f9] text-[#334155] hover:bg-[#e2e8f0]'
            >
              <X className='h-4 w-4' aria-hidden='true' />
            </DialogPrimitive.Close>
          </div>

          <div
            className={cn('bg-[#f1f5f9]', isDesktop ? 'h-[3px]' : 'h-1')}
            role='progressbar'
            aria-label={t('Reading progress')}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(progress * 100)}
          >
            <div
              className='h-full bg-[#2563eb] transition-[width] duration-200'
              style={{ width: `${Math.round(progress * 100)}%` }}
            />
          </div>

          <div
            ref={scrollRef}
            onScroll={measure}
            className={cn(
              'flex-1 overflow-y-auto overscroll-contain',
              isDesktop ? 'px-7 pt-1 pb-6' : 'px-5 pb-5'
            )}
          >
            {agreementBody}
          </div>

          <div
            className={cn(
              'flex border-t border-[#e2e8f0]',
              isDesktop
                ? 'items-center justify-between gap-3 px-6 py-3.5'
                : 'flex-col gap-2.5 px-5 pt-3 pb-7'
            )}
          >
            {onAccept ? (
              <>
                <span
                  className={cn(
                    'text-[13px]',
                    read ? 'text-[#15803d]' : 'text-[#64748b]',
                    !isDesktop && 'text-center text-[12.5px]'
                  )}
                  aria-live='polite'
                >
                  {footerHint}
                </span>
                <button
                  type='button'
                  disabled={!read}
                  onClick={onAccept}
                  className={cn(
                    'border-0 font-semibold transition-colors',
                    isDesktop
                      ? 'h-10 rounded-[10px] px-[18px] text-sm'
                      : 'h-12 rounded-xl text-[15px]',
                    read
                      ? 'cursor-pointer bg-[#2563eb] text-white hover:bg-[#1d4ed8]'
                      : 'cursor-not-allowed bg-[#cbd5e1] text-[#f8fafc]'
                  )}
                >
                  {t('Agree')}
                </button>
              </>
            ) : (
              <DialogPrimitive.Close
                className={cn(
                  'cursor-pointer border-0 bg-[#2563eb] font-semibold text-white hover:bg-[#1d4ed8]',
                  isDesktop
                    ? 'ml-auto h-10 rounded-[10px] px-[18px] text-sm'
                    : 'h-12 rounded-xl text-[15px]'
                )}
              >
                {t('Close')}
              </DialogPrimitive.Close>
            )}
          </div>
        </DialogPrimitive.Popup>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}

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
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

// Model output is untrusted: it runs in an opaque-origin sandbox (no
// allow-same-origin) and this policy blocks every network request.
const SANDBOX_CSP =
  "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; form-action 'none'\">"

type ProbeFrameProps = {
  html: string
  title: string
  className?: string
}

/** Plays generated HTML while the card is on screen, unmounting it off screen. */
export function ProbeFrame(props: ProbeFrameProps) {
  const { t } = useTranslation()
  const boxRef = useRef<HTMLDivElement>(null)
  const [visible, setVisible] = useState(false)

  useEffect(() => {
    const box = boxRef.current
    if (!box) return
    const observer = new IntersectionObserver(
      (entries) => setVisible(entries.some((entry) => entry.isIntersecting)),
      { rootMargin: '200px' }
    )
    observer.observe(box)
    return () => observer.disconnect()
  }, [])

  return (
    <div
      ref={boxRef}
      className={cn('bg-muted relative aspect-[12/7] w-full', props.className)}
    >
      {visible ? (
        <iframe
          title={props.title}
          sandbox='allow-scripts'
          srcDoc={SANDBOX_CSP + props.html}
          className='absolute inset-0 size-full border-0 bg-white'
        />
      ) : (
        <span className='text-muted-foreground absolute inset-0 grid place-items-center text-xs'>
          {t('Paused off screen')}
        </span>
      )}
    </div>
  )
}

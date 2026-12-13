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

// Every result renders in the same fixed viewport and is scaled to the card,
// so pages that size themselves once on load look the same at any card size.
const CANVAS_WIDTH = 1200
const CANVAS_HEIGHT = 700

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
  const [scale, setScale] = useState(0)

  useEffect(() => {
    const box = boxRef.current
    if (!box) return
    const intersection = new IntersectionObserver(
      (entries) => setVisible(entries.some((entry) => entry.isIntersecting)),
      { rootMargin: '200px' }
    )
    const resize = new ResizeObserver(() =>
      setScale(box.clientWidth / CANVAS_WIDTH)
    )
    intersection.observe(box)
    resize.observe(box)
    return () => {
      intersection.disconnect()
      resize.disconnect()
    }
  }, [])

  return (
    <div
      ref={boxRef}
      className={cn(
        'bg-muted relative aspect-[12/7] w-full overflow-hidden',
        props.className
      )}
    >
      {visible && scale > 0 ? (
        <iframe
          title={props.title}
          sandbox='allow-scripts'
          srcDoc={SANDBOX_CSP + props.html}
          width={CANVAS_WIDTH}
          height={CANVAS_HEIGHT}
          style={{ transform: `scale(${scale})` }}
          className='absolute top-0 left-0 origin-top-left border-0 bg-white'
        />
      ) : (
        <span className='text-muted-foreground absolute inset-0 grid place-items-center text-xs'>
          {t('Paused off screen')}
        </span>
      )}
    </div>
  )
}

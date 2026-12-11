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
import { Maximize2, Minimize2, Minus, Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { ButtonGroup, ButtonGroupText } from '@/components/ui/button-group'
import { cn } from '@/lib/utils'

const ZOOM_LEVELS = [0.5, 0.6, 0.7, 0.8, 0.9, 1] as const
const DEFAULT_ZOOM_INDEX = 3

interface EmbeddedShopFrameProps {
  src: string
  title: string
}

// Shows an external shop page in a sandboxed iframe. Zooming scales the page
// down so more of a desktop-width shop fits, and full screen gives it the
// whole window. Both work on cross-origin pages because only our wrapper is
// transformed.
export function EmbeddedShopFrame(props: EmbeddedShopFrameProps) {
  const { t } = useTranslation()
  const containerRef = useRef<HTMLDivElement>(null)
  const [zoomIndex, setZoomIndex] = useState(DEFAULT_ZOOM_INDEX)
  const [fullscreen, setFullscreen] = useState(false)
  const zoom = ZOOM_LEVELS[zoomIndex]

  useEffect(() => {
    const onChange = () => {
      setFullscreen(document.fullscreenElement === containerRef.current)
    }
    document.addEventListener('fullscreenchange', onChange)
    return () => document.removeEventListener('fullscreenchange', onChange)
  }, [])

  const toggleFullscreen = async () => {
    if (document.fullscreenElement) {
      await document.exitFullscreen()
      return
    }
    await containerRef.current?.requestFullscreen()
  }

  const toolbar = (
    <div className='flex flex-wrap items-center justify-between gap-2'>
      <p className='text-muted-foreground text-xs'>
        {t('Scroll inside the page to see more products')}
      </p>
      <div className='flex items-center gap-2'>
        <ButtonGroup aria-label={t('Zoom')}>
          <Button
            variant='outline'
            size='icon-sm'
            aria-label={t('Zoom out')}
            disabled={zoomIndex === 0}
            onClick={() => setZoomIndex(zoomIndex - 1)}
          >
            <Minus />
          </Button>
          <ButtonGroupText className='h-7 min-w-14 justify-center text-xs tabular-nums'>
            {Math.round(zoom * 100)}%
          </ButtonGroupText>
          <Button
            variant='outline'
            size='icon-sm'
            aria-label={t('Zoom in')}
            disabled={zoomIndex === ZOOM_LEVELS.length - 1}
            onClick={() => setZoomIndex(zoomIndex + 1)}
          >
            <Plus />
          </Button>
        </ButtonGroup>
        <Button
          variant='outline'
          size='sm'
          className='gap-1.5'
          onClick={toggleFullscreen}
        >
          {fullscreen ? <Minimize2 /> : <Maximize2 />}
          {fullscreen ? t('Exit full screen') : t('Full screen')}
        </Button>
      </div>
    </div>
  )

  return (
    <div
      ref={containerRef}
      className={cn(
        'bg-background flex flex-col gap-2',
        fullscreen && 'h-full p-3'
      )}
    >
      {toolbar}
      <div
        className={cn(
          'overflow-hidden rounded-lg border',
          fullscreen ? 'min-h-0 flex-1' : 'h-[760px]'
        )}
      >
        <iframe
          src={props.src}
          title={props.title}
          allow='clipboard-write'
          // The shop is cross-origin and needs its own origin for cookies and checkout.
          // oxlint-disable-next-line react/iframe-missing-sandbox
          sandbox='allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-top-navigation-by-user-activation'
          referrerPolicy='no-referrer-when-downgrade'
          className='bg-background block origin-top-left border-0'
          style={{
            width: `${100 / zoom}%`,
            height: `${100 / zoom}%`,
            transform: `scale(${zoom})`,
          }}
        />
      </div>
    </div>
  )
}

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

import { AUTH_SHOWCASE_SLIDES } from '@/features/auth/lib/auth-showcase-slides'
import { useMediaQuery } from '@/hooks/use-media-query'

const SLIDE_INTERVAL_MS = 5000

/** The desktop image carousel on the right of the sign-in and sign-up pages. */
export function AuthShowcase() {
  const { t } = useTranslation()
  const [active, setActive] = useState(0)
  const paused = useRef(false)
  const reducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)')

  useEffect(() => {
    if (reducedMotion) return
    const timer = window.setInterval(() => {
      if (paused.current) return
      setActive((current) => (current + 1) % AUTH_SHOWCASE_SLIDES.length)
    }, SLIDE_INTERVAL_MS)
    return () => window.clearInterval(timer)
  }, [reducedMotion])

  return (
    <div
      className='relative h-full w-full overflow-hidden rounded-[24px] bg-[#1e1b4b]'
      onMouseEnter={() => {
        paused.current = true
      }}
      onMouseLeave={() => {
        paused.current = false
      }}
    >
      {AUTH_SHOWCASE_SLIDES.map((slide, index) => (
        <img
          key={slide.src}
          src={slide.src}
          alt={t(slide.alt)}
          aria-hidden={index !== active}
          decoding='async'
          fetchPriority={index === 0 ? 'high' : 'low'}
          className='absolute inset-0 h-full w-full object-cover transition-opacity duration-1000 ease-in-out motion-reduce:transition-none'
          style={{
            objectPosition: slide.position,
            opacity: index === active ? 1 : 0,
          }}
        />
      ))}

      <div
        className='pointer-events-none absolute inset-x-0 bottom-0 h-[340px]'
        style={{
          background:
            'linear-gradient(to top, rgba(2,6,23,.78), rgba(2,6,23,0))',
        }}
      />

      <div className='absolute right-12 bottom-11 left-12 flex flex-col gap-[18px] text-white'>
        <h2 className='m-0 max-w-[560px] text-[34px] leading-[1.3] font-bold'>
          {t('One API for the leading AI models')}
        </h2>
        <div className='flex items-center justify-between gap-4'>
          <div className='text-[13px] text-[#e2e8f0]' aria-live='polite'>
            {t('AI generated')} · {t(AUTH_SHOWCASE_SLIDES[active].caption)}
          </div>
          <div className='flex items-center gap-1.5'>
            {AUTH_SHOWCASE_SLIDES.map((slide, index) => (
              <button
                key={slide.src}
                type='button'
                aria-label={t('Show image {{index}}', { index: index + 1 })}
                aria-current={index === active}
                onClick={() => setActive(index)}
                className='h-2 cursor-pointer rounded-full border-0 p-0 transition-all duration-300'
                style={{
                  width: index === active ? 24 : 8,
                  background:
                    index === active ? '#ffffff' : 'rgba(255,255,255,.5)',
                }}
              />
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}

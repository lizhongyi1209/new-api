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
import { useId } from 'react'

import { cn } from '@/lib/utils'

type O1KeyLogoProps = {
  /** Wordmark font size in px; the ring icon scales with it. */
  size?: number
  tone?: 'dark' | 'light'
  className?: string
}

/**
 * The O1KEY logo: the gradient ring and the "ōkey" wordmark (read o1key).
 * The bar over the o sits flush with the top of the k.
 */
export function O1KeyLogo({
  size = 22,
  tone = 'dark',
  className,
}: O1KeyLogoProps) {
  const gradientId = useId()
  const iconSize = Math.round((size * 28) / 22)
  const color = tone === 'dark' ? '#0f172a' : '#ffffff'

  return (
    <span
      className={cn('inline-flex items-center', className)}
      style={{ gap: Math.round((size * 9) / 22) }}
    >
      <svg
        width={iconSize}
        height={iconSize}
        viewBox='0 0 28 28'
        aria-hidden='true'
        className='shrink-0'
      >
        <defs>
          <linearGradient id={gradientId} x1='0' y1='0' x2='1' y2='1'>
            <stop offset='0' stopColor='#3b82f6' />
            <stop offset='.5' stopColor='#8b5cf6' />
            <stop offset='1' stopColor='#ec4899' />
          </linearGradient>
        </defs>
        <circle
          cx='14'
          cy='14'
          r='10'
          fill='none'
          stroke={`url(#${gradientId})`}
          strokeWidth='5'
        />
      </svg>
      <span
        role='img'
        aria-label='o1key'
        className='inline-flex items-baseline leading-none font-bold'
        style={{
          fontSize: size,
          letterSpacing: '.02em',
          color,
          fontFamily: "'Inter Variable', Inter, system-ui, sans-serif",
        }}
      >
        <span className='relative inline-block'>
          o
          <span
            className='absolute'
            style={{
              left: '8%',
              width: '84%',
              top: '.137em',
              height: '.1em',
              borderRadius: '.1em',
              background: 'currentColor',
            }}
          />
        </span>
        key
      </span>
    </span>
  )
}

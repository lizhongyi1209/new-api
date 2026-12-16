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
import '@fontsource-variable/inter'
import { Link } from '@tanstack/react-router'
import { Trans, useTranslation } from 'react-i18next'

import { useMediaQuery } from '@/hooks/use-media-query'
import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'

import { AuthShowcase } from './components/auth-showcase'
import { O1KeyLogo } from './components/o1key-logo'
import { AUTH_SHOWCASE_SLIDES } from './lib/auth-showcase-slides'

type AuthTab = 'sign-in' | 'sign-up'

type AuthLayoutProps = {
  children: React.ReactNode
  title?: string
  /** Shows the sign-in / sign-up switch with this tab selected. */
  tab?: AuthTab
}

const AUTH_FONT_FAMILY =
  "'Inter Variable', Inter, 'Noto Sans SC', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, sans-serif"

export function AuthLayout({ children, title, tab }: AuthLayoutProps) {
  const isDesktop = useMediaQuery('(min-width: 900px)')

  return (
    <div
      className='min-h-svh bg-white text-[#0f172a] antialiased'
      style={{ fontFamily: AUTH_FONT_FAMILY }}
    >
      {isDesktop ? (
        <div className='flex h-svh'>
          <div className='flex min-w-[600px] flex-1 flex-col overflow-y-auto px-24 pt-9 pb-8'>
            <Link
              to='/'
              className='flex self-start transition-opacity hover:opacity-80'
            >
              <O1KeyLogo size={22} />
            </Link>
            <div className='mx-auto flex w-[408px] flex-1 flex-col justify-center gap-6 py-8'>
              <AuthHeading title={title} tab={tab} />
              {children}
            </div>
            <AuthFooter />
          </div>
          {/* The art stays close to portrait: on wide screens the form column
              grows instead, so the picture is neither cropped nor enlarged. */}
          <div
            className='box-border shrink-0 py-4 pr-4'
            style={{
              width:
                'min(calc(100vw - 600px), calc((100svh - 2rem) * 0.9 + 1rem))',
            }}
          >
            <AuthShowcase />
          </div>
        </div>
      ) : (
        <div className='relative min-h-svh pt-[182px]'>
          <MobileBanner />
          <div className='relative z-[1] flex min-h-[calc(100svh-182px)] flex-col gap-4 rounded-t-[22px] bg-white px-5 pt-6 pb-5'>
            <AuthHeading title={title} tab={tab} mobile />
            {children}
            <AuthFooter className='mt-auto pt-4 text-[11.5px] leading-normal' />
          </div>
        </div>
      )}
    </div>
  )
}

function AuthHeading({
  title,
  tab,
  mobile = false,
}: {
  title?: string
  tab?: AuthTab
  mobile?: boolean
}) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const registrationOpen =
    !status?.self_use_mode_enabled && status?.register_enabled !== false

  if (!title && !tab) return null

  return (
    <>
      {title && (
        <div className='flex flex-col items-center gap-1 text-center'>
          <h1
            className={cn(
              'm-0 font-bold',
              mobile ? 'text-2xl' : 'text-[30px] leading-tight'
            )}
          >
            {title}
          </h1>
          {mobile && tab && (
            <p className='m-0 text-[13.5px] text-[#64748b]'>
              {t('One API for the leading AI models')}
            </p>
          )}
        </div>
      )}
      {tab && registrationOpen && (
        <nav
          aria-label={t('Sign in or sign up')}
          className='grid grid-cols-2 gap-1 rounded-[12px] bg-[#f1f5f9] p-1'
        >
          <AuthTabLink to='/sign-in' active={tab === 'sign-in'} mobile={mobile}>
            {t('Sign in')}
          </AuthTabLink>
          <AuthTabLink to='/sign-up' active={tab === 'sign-up'} mobile={mobile}>
            {t('Sign up')}
          </AuthTabLink>
        </nav>
      )}
    </>
  )
}

function AuthTabLink({
  to,
  active,
  mobile,
  children,
}: {
  to: '/sign-in' | '/sign-up'
  active: boolean
  mobile: boolean
  children: React.ReactNode
}) {
  return (
    <Link
      to={to}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'flex items-center justify-center rounded-[9px] text-sm font-semibold no-underline transition-colors',
        mobile ? 'h-9' : 'h-[38px]',
        active
          ? 'bg-white text-[#0f172a] shadow-[0_1px_3px_rgba(15,23,42,.12)]'
          : 'text-[#64748b] hover:text-[#0f172a]'
      )}
    >
      {children}
    </Link>
  )
}

function MobileBanner() {
  const { t } = useTranslation()
  const slide = AUTH_SHOWCASE_SLIDES[0]
  return (
    <div className='absolute inset-x-0 top-0 h-[210px] overflow-hidden'>
      <img
        src={slide.src}
        alt={t(slide.alt)}
        fetchPriority='high'
        className='absolute inset-0 h-full w-full object-cover'
        style={{ objectPosition: '50% 42%' }}
      />
      <div
        className='absolute inset-0'
        style={{
          background:
            'linear-gradient(to bottom, rgba(2,6,23,.55), rgba(2,6,23,0) 55%)',
        }}
      />
      <Link to='/' className='absolute top-[18px] left-5 flex'>
        <O1KeyLogo size={19} tone='light' />
      </Link>
      <div className='absolute top-5 right-5 rounded-full bg-[rgba(15,23,42,.4)] px-2 py-[3px] text-[11px] text-white'>
        {t('AI generated')}
      </div>
    </div>
  )
}

function AuthFooter({ className }: { className?: string }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const sourceCodeUrl = status?.source_code_url?.trim()

  return (
    <div
      className={cn(
        'text-center text-xs leading-[1.7] text-[#64748b]',
        className
      )}
    >
      <Trans
        t={t}
        i18nKey='Built on the open-source project <project>New API</project>'
        components={{
          project: (
            <a
              href='https://github.com/QuantumNous/new-api'
              target='_blank'
              rel='noopener noreferrer'
              className='text-[#475569] hover:text-[#1d4ed8] hover:underline'
            />
          ),
        }}
      />
      {sourceCodeUrl && (
        <>
          {' · '}
          <a
            href={sourceCodeUrl}
            target='_blank'
            rel='noopener noreferrer'
            className='text-[#475569] hover:text-[#1d4ed8] hover:underline'
          >
            {t('Source code')}
          </a>
        </>
      )}
      <br />
      {t('API relay only; no content generation service')}
    </div>
  )
}

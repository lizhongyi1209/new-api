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
import { useNavigate } from '@tanstack/react-router'
import {
  BookOpen,
  Check,
  ChevronsUpDown,
  ExternalLink,
  Languages,
  LogOut,
  Palette,
  Settings,
  ShieldCheck,
  User,
  Wallet,
} from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfigDrawer } from '@/components/config-drawer'
import { SignOutDialog } from '@/components/sign-out-dialog'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  SidebarFooter,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@/components/ui/sidebar'
import { useTheme } from '@/context/theme-provider'
import { useIsSidebarModuleVisible } from '@/hooks/use-sidebar-config'
import { useStatus } from '@/hooks/use-status'
import { useUserDisplay } from '@/hooks/use-user-display'
import {
  INTERFACE_LANGUAGE_OPTIONS,
  normalizeInterfaceLanguage,
} from '@/i18n/languages'
import { api } from '@/lib/api'
import { getUserAvatarFallback, getUserAvatarStyle } from '@/lib/avatar'
import { parseHeaderNavModulesFromStatus } from '@/lib/nav-modules'
import { ROLE } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

/**
 * The account card at the bottom of the console sidebar. Its menu holds the
 * account pages, docs, language, theme settings and sign out (formerly in the
 * top bar).
 */
export function SidebarAccount() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const { state, isMobile, setOpenMobile } = useSidebar()
  const collapsed = state === 'collapsed' && !isMobile
  const { status } = useStatus()
  const { theme } = useTheme()
  const user = useAuthStore((s) => s.auth.user)
  const { displayName, roleLabel } = useUserDisplay(user)
  const [signOutOpen, setSignOutOpen] = useState(false)
  const [themeOpen, setThemeOpen] = useState(false)
  const isSuperAdmin = user?.role === ROLE.SUPER_ADMIN
  const isWalletVisible = useIsSidebarModuleVisible('/wallet')
  const isSecurityVisible = useIsSidebarModuleVisible('/security')

  const avatarName = user?.username || displayName
  const avatarFallback = getUserAvatarFallback(avatarName)
  const avatarStyle = useMemo(
    () => getUserAvatarStyle(avatarName),
    [avatarName]
  )

  const modules = parseHeaderNavModulesFromStatus(
    status as Record<string, unknown> | null
  )
  const docsLink =
    typeof status?.docs_link === 'string' ? status.docs_link.trim() : ''
  const showDocs = modules?.docs !== false

  const currentLanguage = normalizeInterfaceLanguage(i18n.language)
  const currentLanguageLabel =
    INTERFACE_LANGUAGE_OPTIONS.find((lang) => lang.code === currentLanguage)
      ?.label ?? currentLanguage
  let themeLabel = t('System')
  if (theme === 'light') themeLabel = t('Light')
  if (theme === 'dark') themeLabel = t('Dark')

  const changeLanguage = useCallback(
    async (code: string) => {
      await i18n.changeLanguage(code)
      if (!user) return
      try {
        await api.put('/api/user/self', { language: code })
      } catch {
        // Best-effort persistence; the UI already switched.
      }
    },
    [i18n, user]
  )

  const go = (to: string, params?: Record<string, string>) => {
    if (isMobile) setOpenMobile(false)
    navigate({ to, params } as Parameters<typeof navigate>[0])
  }

  const avatar = (size: 'sm' | 'md') => (
    <Avatar className={size === 'sm' ? 'size-8' : 'size-9'}>
      <AvatarFallback
        className='text-xs font-semibold text-white'
        style={avatarStyle}
      >
        {avatarFallback}
      </AvatarFallback>
    </Avatar>
  )

  return (
    <SidebarFooter className='border-sidebar-border border-t p-2'>
      <SidebarMenu>
        <SidebarMenuItem>
          <DropdownMenu modal={false}>
            <DropdownMenuTrigger
              render={
                <SidebarMenuButton
                  size='lg'
                  tooltip={collapsed ? displayName : undefined}
                  className='data-popup-open:bg-sidebar-accent'
                />
              }
            >
              {avatar('sm')}
              <span className='flex min-w-0 flex-1 flex-col text-start leading-tight'>
                <span className='truncate text-[13.5px] font-semibold'>
                  {displayName}
                </span>
                <span className='text-muted-foreground truncate text-[11.5px]'>
                  {roleLabel}
                </span>
              </span>
              <ChevronsUpDown className='text-muted-foreground ms-auto size-4' />
            </DropdownMenuTrigger>
            <DropdownMenuContent
              side={collapsed ? 'right' : 'top'}
              align={collapsed ? 'end' : 'start'}
              sideOffset={8}
              positionerClassName='z-70'
              className={cn('w-64', !collapsed && 'min-w-(--anchor-width)')}
            >
              <div className='flex items-center gap-2.5 px-2 py-2'>
                {avatar('md')}
                <div className='flex min-w-0 flex-col'>
                  <span className='truncate text-sm font-semibold'>
                    {displayName}
                  </span>
                  {user?.email && (
                    <span className='text-muted-foreground truncate text-xs'>
                      {user.email}
                    </span>
                  )}
                </div>
              </div>
              <DropdownMenuSeparator />

              <DropdownMenuItem onClick={() => go('/profile')}>
                <User className='size-4' />
                {t('Profile')}
              </DropdownMenuItem>
              {isSecurityVisible && (
                <DropdownMenuItem onClick={() => go('/security')}>
                  <ShieldCheck className='size-4' />
                  {t('Security & Access')}
                </DropdownMenuItem>
              )}
              {isWalletVisible && (
                <DropdownMenuItem onClick={() => go('/wallet')}>
                  <Wallet className='size-4' />
                  {t('Wallet')}
                </DropdownMenuItem>
              )}
              {isSuperAdmin && (
                <DropdownMenuItem
                  onClick={() =>
                    go('/system-settings/site/$section', {
                      section: 'system-info',
                    })
                  }
                >
                  <Settings className='size-4' />
                  {t('System Settings')}
                </DropdownMenuItem>
              )}

              <DropdownMenuSeparator />

              {showDocs &&
                (docsLink ? (
                  <DropdownMenuItem
                    render={
                      <a
                        href={docsLink}
                        target='_blank'
                        rel='noopener noreferrer'
                      />
                    }
                  >
                    <BookOpen className='size-4' />
                    {t('Docs')}
                    <ExternalLink className='text-muted-foreground ms-auto size-3.5' />
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem render={<a href='/docs' />}>
                    <BookOpen className='size-4' />
                    {t('Docs')}
                  </DropdownMenuItem>
                ))}
              <DropdownMenuSub>
                <DropdownMenuSubTrigger>
                  <Languages className='size-4' />
                  {t('Language')}
                  <span className='text-muted-foreground ms-auto text-xs'>
                    {currentLanguageLabel}
                  </span>
                </DropdownMenuSubTrigger>
                <DropdownMenuSubContent positionerClassName='z-70'>
                  {INTERFACE_LANGUAGE_OPTIONS.map((lang) => (
                    <DropdownMenuItem
                      key={lang.code}
                      onClick={() => changeLanguage(lang.code)}
                    >
                      {lang.label}
                      <Check
                        className={cn(
                          'ms-auto size-3.5',
                          currentLanguage !== lang.code && 'invisible'
                        )}
                      />
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuSubContent>
              </DropdownMenuSub>
              <DropdownMenuItem onClick={() => setThemeOpen(true)}>
                <Palette className='size-4' />
                {t('Theme Settings')}
                <span className='text-muted-foreground ms-auto text-xs'>
                  {themeLabel}
                </span>
              </DropdownMenuItem>

              <DropdownMenuSeparator />

              <DropdownMenuItem
                variant='destructive'
                onClick={() => setSignOutOpen(true)}
              >
                <LogOut className='size-4' />
                {t('Log out')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </SidebarMenuItem>
      </SidebarMenu>

      <ConfigDrawer open={themeOpen} onOpenChange={setThemeOpen} />
      <SignOutDialog open={signOutOpen} onOpenChange={setSignOutOpen} />
    </SidebarFooter>
  )
}

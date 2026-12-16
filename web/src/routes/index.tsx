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
import { createFileRoute, redirect } from '@tanstack/react-router'

import { saveAffiliateCode } from '@/features/auth/lib/storage'
import { resolveAuthentication } from '@/lib/auth-session'
import { useAuthStore } from '@/stores/auth-store'

// The site has no public home page: visitors land on sign-in, signed-in
// users on the dashboard. Old /?aff= invite links open the sign-up page with
// their invite code kept.
export const Route = createFileRoute('/')({
  beforeLoad: async ({ location }) => {
    const aff = new URLSearchParams(location.searchStr).get('aff')?.trim()
    if (aff) saveAffiliateCode(aff)
    await resolveAuthentication()
    const { auth } = useAuthStore.getState()
    if (auth.user) throw redirect({ to: '/dashboard', replace: true })
    throw redirect({ to: aff ? '/sign-up' : '/sign-in', replace: true })
  },
})

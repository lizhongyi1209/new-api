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
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { api } from '@/lib/api'

type Rule = { group: string; model: string; ratio: number }

/** The per-user group ratios of one user, with a link to edit them. */
export function UserSpecialPricesCard(props: { userId: number }) {
  const { t } = useTranslation()
  const [own, setOwn] = useState<Rule[]>([])
  useEffect(() => {
    let active = true
    api
      .get('/api/option/user_group_ratio')
      .then((res) => {
        const users = (res.data?.data ?? []) as {
          user_id: number
          rules: Rule[]
        }[]
        if (active) {
          setOwn(users.find((u) => u.user_id === props.userId)?.rules ?? [])
        }
      })
      .catch(() => {
        // The card stays empty when the list cannot be loaded.
      })
    return () => {
      active = false
    }
  }, [props.userId])

  return (
    <div className='flex flex-col gap-3 rounded-2xl border p-4'>
      <div className='flex items-center justify-between gap-2'>
        <h3 className='text-sm font-medium'>{t('Special prices')}</h3>
        <span className='bg-primary/10 text-primary rounded-full px-2 text-xs leading-5'>
          {t('{{count}} rules', { count: own.length })}
        </span>
      </div>
      {own.length === 0 ? (
        <p className='text-muted-foreground text-xs'>
          {t('This user pays the group prices.')}
        </p>
      ) : (
        <table className='w-full border-collapse text-[13px] tabular-nums'>
          <thead>
            <tr className='text-muted-foreground'>
              <th className='border-b py-1.5 text-left font-medium'>
                {t('Group · model')}
              </th>
              <th className='border-b py-1.5 text-right font-medium'>
                {t('Ratio')}
              </th>
            </tr>
          </thead>
          <tbody>
            {own.map((rule) => (
              <tr key={`${rule.group}-${rule.model}`}>
                <td className='border-border/60 border-b py-1.5'>
                  {rule.group} ·{' '}
                  {rule.model ? (
                    <span className='font-mono text-xs'>{rule.model}</span>
                  ) : (
                    <span className='text-muted-foreground'>
                      {t('All models')}
                    </span>
                  )}
                </td>
                <td className='border-border/60 border-b py-1.5 text-right font-medium'>
                  {rule.ratio}x
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <a
        href='/system-settings/billing/group-pricing'
        className='text-primary text-sm'
      >
        {t('Manage this user’s special prices')} →
      </a>
    </div>
  )
}

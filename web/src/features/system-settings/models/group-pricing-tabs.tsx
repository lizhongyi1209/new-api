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
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { GroupModelRatioSettings } from './group-model-ratio-settings'
import { UserGroupRatioSettings } from './user-group-ratio-settings'

type GroupPricingTabsProps = {
  groupRatioCard: ReactNode
  groupRatio: string
  groupGroupRatio: string
  groupModelRatio: string
}

/** Group Pricing page: group ratios, per-model group ratios, per-user prices. */
export function GroupPricingTabs(props: GroupPricingTabsProps) {
  const { t } = useTranslation()
  return (
    <Tabs defaultValue='groups' className='gap-5'>
      <div className='overflow-x-auto pb-1'>
        <TabsList aria-label={t('Group Pricing')} className='w-fit min-w-max'>
          <TabsTrigger value='groups' className='px-4'>
            {t('Group ratios')}
          </TabsTrigger>
          <TabsTrigger value='models' className='px-4'>
            {t('Per-model group ratios')}
          </TabsTrigger>
          <TabsTrigger value='users' className='px-4'>
            {t('User special prices')}
          </TabsTrigger>
        </TabsList>
      </div>
      <TabsContent value='groups'>{props.groupRatioCard}</TabsContent>
      <TabsContent value='models'>
        <GroupModelRatioSettings
          defaultValue={props.groupModelRatio}
          groupRatio={props.groupRatio}
        />
      </TabsContent>
      <TabsContent value='users'>
        <UserGroupRatioSettings
          groupRatio={props.groupRatio}
          groupGroupRatio={props.groupGroupRatio}
          groupModelRatio={props.groupModelRatio}
        />
      </TabsContent>
    </Tabs>
  )
}

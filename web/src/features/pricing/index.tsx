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
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTableViewModeToggle } from '@/components/data-table'
import { PageTransition } from '@/components/page-transition'

import {
  LoadingSkeleton,
  EmptyState,
  SearchBar,
  PricingTable,
  ModelCardGrid,
  ModelDetailsDrawer,
} from './components'
import { VendorFilterBar } from './components/vendor-filter-bar'
import { FILTER_ALL, VIEW_MODES } from './constants'
import { useFilters } from './hooks/use-filters'
import { usePricingData } from './hooks/use-pricing-data'

export function Pricing() {
  const { t } = useTranslation()
  const [selectedModelName, setSelectedModelName] = useState<string | null>(
    null
  )

  const {
    models,
    vendors,
    groupRatio,
    usableGroup,
    endpointMap,
    autoGroups,
    modelOrder,
    isLoading,
    priceRate,
    usdExchangeRate,
  } = usePricingData()

  const {
    searchInput,
    vendorFilter,
    groupFilter,
    quotaTypeFilter,
    endpointTypeFilter,
    tagFilter,
    tokenUnit,
    viewMode,
    showRechargePrice,
    setSearchInput,
    setVendorFilter,
    setGroupFilter,
    setQuotaTypeFilter,
    setEndpointTypeFilter,
    setTagFilter,
    setViewMode,
    filteredModels,
    hasActiveFilters,
    clearFilters,
    clearSearch,
  } = useFilters(models || [], modelOrder)

  const handleModelClick = useCallback((modelName: string) => {
    setSelectedModelName(modelName)
  }, [])

  const selectedModel = useMemo(
    () =>
      selectedModelName
        ? (models || []).find(
            (model) => model.model_name === selectedModelName
          ) || null
        : null,
    [models, selectedModelName]
  )

  // The console model square filters by vendor only. Filters set by older
  // links (group, billing type, endpoint, tag) are cleared so nothing hidden
  // narrows the list.
  useEffect(() => {
    if (groupFilter !== FILTER_ALL) setGroupFilter(FILTER_ALL)
    if (quotaTypeFilter !== FILTER_ALL) setQuotaTypeFilter(FILTER_ALL)
    if (endpointTypeFilter !== FILTER_ALL) setEndpointTypeFilter(FILTER_ALL)
    if (tagFilter !== FILTER_ALL) setTagFilter(FILTER_ALL)
  }, [
    groupFilter,
    quotaTypeFilter,
    endpointTypeFilter,
    tagFilter,
    setGroupFilter,
    setQuotaTypeFilter,
    setEndpointTypeFilter,
    setTagFilter,
  ])

  const handleClearAll = useCallback(() => {
    clearFilters()
    clearSearch()
  }, [clearFilters, clearSearch])

  const renderPricingContent = () => {
    if (filteredModels.length === 0) {
      return (
        <EmptyState
          searchQuery={searchInput}
          hasActiveFilters={hasActiveFilters}
          onClearFilters={handleClearAll}
        />
      )
    }

    if (viewMode === VIEW_MODES.CARD) {
      return (
        <ModelCardGrid
          models={filteredModels}
          onModelClick={handleModelClick}
          priceRate={priceRate}
          usdExchangeRate={usdExchangeRate}
          tokenUnit={tokenUnit}
          showRechargePrice={showRechargePrice}
          selectedGroup={groupFilter}
        />
      )
    }

    return (
      <PricingTable
        models={filteredModels}
        priceRate={priceRate}
        usdExchangeRate={usdExchangeRate}
        tokenUnit={tokenUnit}
        showRechargePrice={showRechargePrice}
        selectedGroup={groupFilter}
        onModelClick={handleModelClick}
      />
    )
  }

  if (isLoading) {
    return (
      <div className='h-full overflow-y-auto px-4 py-5 sm:px-6'>
        <LoadingSkeleton viewMode={viewMode} />
      </div>
    )
  }

  return (
    <div className='h-full overflow-y-auto'>
      <PageTransition className='mx-auto w-full max-w-[1800px] space-y-4 px-4 py-5 sm:px-6'>
        <header className='flex flex-wrap items-baseline gap-x-3 gap-y-1'>
          <h1 className='text-lg font-bold'>{t('Model Square')}</h1>
          <p className='text-muted-foreground text-sm'>
            {t('This site currently has {{count}} models enabled', {
              count: models?.length || 0,
            })}
          </p>
        </header>

        <div className='flex flex-wrap items-center gap-3'>
          <SearchBar
            value={searchInput}
            onChange={setSearchInput}
            onClear={clearSearch}
            placeholder={t('Search model name, provider, endpoint, or tag...')}
            className='w-full max-w-xl min-w-0 flex-1'
          />
          <span className='text-muted-foreground text-sm'>
            {t('{{count}} models', { count: filteredModels.length })}
          </span>
          <div className='ms-auto'>
            <DataTableViewModeToggle value={viewMode} onChange={setViewMode} />
          </div>
        </div>

        <VendorFilterBar
          vendors={vendors || []}
          models={models || []}
          value={vendorFilter}
          onChange={setVendorFilter}
        />

        <main className='min-w-0'>{renderPricingContent()}</main>

        {selectedModel && (
          <ModelDetailsDrawer
            open={Boolean(selectedModel)}
            onOpenChange={(open) => {
              if (!open) setSelectedModelName(null)
            }}
            model={selectedModel}
            groupRatio={selectedModel.group_ratio ?? groupRatio ?? {}}
            usableGroup={usableGroup || {}}
            endpointMap={
              (endpointMap as Record<
                string,
                { path?: string; method?: string }
              >) || {}
            }
            autoGroups={autoGroups || []}
            priceRate={priceRate ?? 1}
            usdExchangeRate={usdExchangeRate ?? 1}
            tokenUnit={tokenUnit}
            showRechargePrice={showRechargePrice}
          />
        )}
      </PageTransition>
    </div>
  )
}

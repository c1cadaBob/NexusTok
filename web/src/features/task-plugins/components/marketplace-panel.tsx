/*
Copyright (C) 2023-2026 c1cadaBob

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

For commercial licensing, please contact support@c1cadabob.dev
*/
import { useQuery } from '@tanstack/react-query'
import { RefreshCw, Settings2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { resolveLocalizedText } from '@/lib/localized-text'

import { listMarketplaceSources, listTaskPlugins } from '../api'
import {
  deriveInstallState,
  getMarketplaceUpdates,
  type MarketplaceUpdate,
  indexHasIntegrityHashes,
  isDefaultMarketplaceSource,
  marketplaceKinds,
  findRevokedEntry,
} from '../lib/marketplace'
import { fetchMarketplaceIndex } from '../lib/marketplace-install'
import type { MarketplaceIndex, MarketplaceSource } from '../types'
import {
  MarketplaceInstallDialog,
  type MarketplaceInstallTarget,
} from './marketplace-install-dialog'
import { MarketplacePluginCard } from './marketplace-plugin-card'
import { MarketplaceSourcesDialog } from './marketplace-sources-dialog'
import { MarketplaceUpdatesDialog } from './marketplace-updates-dialog'

export function MarketplacePanel() {
  const { t } = useTranslation()
  const [sourcesOpen, setSourcesOpen] = useState(false)
  const [selectedSourceUrl, setSelectedSourceUrl] = useState('')
  const [installTarget, setInstallTarget] =
    useState<MarketplaceInstallTarget | null>(null)

  const sourcesQuery = useQuery({
    queryKey: ['task-plugin-marketplace-sources'],
    queryFn: listMarketplaceSources,
  })
  const installedQuery = useQuery({
    queryKey: ['task-plugins'],
    queryFn: listTaskPlugins,
  })
  const sources = sourcesQuery.data ?? []
  const selectedSource =
    sources.find((source) => source.index_url === selectedSourceUrl) ??
    sources[0]

  // Only the selected source is requested. Alternate sources stay idle until
  // the administrator explicitly switches to them.
  const indexQuery = useQuery({
    queryKey: ['task-plugin-marketplace', selectedSource?.index_url],
    enabled: Boolean(selectedSource),
    retry: false,
    meta: { errorToast: false },
    queryFn: async (): Promise<MarketplaceIndex> => {
      if (!selectedSource) throw new Error('marketplace source is not selected')
      return fetchMarketplaceIndex(selectedSource.index_url)
    },
  })

  return (
    <>
      <div className='h-full space-y-4 overflow-y-auto'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Plugin indexes are fetched by your browser. Installing runs the same review and admission pipeline as a manual upload.'
            )}
          </p>
          <div className='flex shrink-0 gap-2'>
            <Button
              variant='outline'
              size='sm'
              disabled={!selectedSource || indexQuery.isFetching}
              onClick={() => {
                void indexQuery.refetch()
                void installedQuery.refetch()
              }}
            >
              <RefreshCw />
              {t('Refresh')}
            </Button>
            <Button
              variant='outline'
              size='sm'
              onClick={() => setSourcesOpen(true)}
            >
              <Settings2 />
              {t('Manage sources')}
            </Button>
          </div>
        </div>

        {sourcesQuery.isLoading && <Skeleton className='h-24 w-full' />}

        {!sourcesQuery.isLoading && sources.length === 0 && (
          <Empty className='border'>
            <EmptyHeader>
              <EmptyTitle>{t('No marketplace sources configured.')}</EmptyTitle>
              <EmptyDescription>
                {t('Add an index URL to browse installable plugins.')}
              </EmptyDescription>
            </EmptyHeader>
            <Button onClick={() => setSourcesOpen(true)}>
              {t('Manage sources')}
            </Button>
          </Empty>
        )}

        {sources.length > 1 && selectedSource && (
          <ToggleGroup
            value={[selectedSource.index_url]}
            onValueChange={(value) => {
              const nextSourceUrl = value.find(
                (item) => item !== selectedSource.index_url
              )
              if (nextSourceUrl) setSelectedSourceUrl(nextSourceUrl)
            }}
            aria-label={t('Marketplace sources')}
            variant='outline'
            size='sm'
            className='max-w-full overflow-x-auto'
          >
            {sources.map((source) => (
              <ToggleGroupItem
                key={`${source.index_url}|${source.name}`}
                value={source.index_url}
              >
                {t(source.name)}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        )}

        {selectedSource && (
          <MarketplaceSourceSection
            key={`${selectedSource.index_url}|${selectedSource.name}`}
            source={selectedSource}
            index={indexQuery.data}
            isLoading={indexQuery.isLoading || installedQuery.isLoading}
            error={indexQuery.error}
            installedError={installedQuery.isError}
            installed={installedQuery.data ?? []}
            onInstall={setInstallTarget}
          />
        )}
      </div>

      <MarketplaceSourcesDialog
        open={sourcesOpen}
        onOpenChange={setSourcesOpen}
      />
      <MarketplaceInstallDialog
        key={`${installTarget?.plugin.key ?? ''}-${installTarget?.version ?? ''}`}
        target={installTarget}
        onOpenChange={(open) => {
          if (!open) setInstallTarget(null)
        }}
      />
    </>
  )
}

type MarketplaceSourceSectionProps = {
  source: MarketplaceSource
  index?: MarketplaceIndex
  isLoading: boolean
  error: Error | null
  installedError: boolean
  installed: Awaited<ReturnType<typeof listTaskPlugins>>
  onInstall: (target: MarketplaceInstallTarget) => void
}

function MarketplaceSourceSection(props: MarketplaceSourceSectionProps) {
  const { t, i18n } = useTranslation()
  const [batch, setBatch] = useState<{
    index: MarketplaceIndex
    updates: MarketplaceUpdate[]
  } | null>(null)
  const [term, setTerm] = useState('')
  const [kind, setKind] = useState('all')
  const query = term.trim().toLowerCase()
  const matches =
    props.index?.plugins.filter(
      (plugin) =>
        (kind === 'all' || marketplaceKinds(plugin).includes(kind)) &&
        (!query ||
          [
            plugin.key,
            plugin.name,
            plugin.code,
            plugin.author?.login,
            ...(plugin.models ?? []),
            resolveLocalizedText(plugin.description, i18n.language),
          ].some((value) => value?.toLowerCase().includes(query)))
    ) ?? []
  const updates = props.index
    ? getMarketplaceUpdates(
        { ...props.index, plugins: matches },
        props.installed,
        props.source.index_url
      )
    : []
  const isOfficial = isDefaultMarketplaceSource(props.source.index_url)
  const missingHashes = props.index
    ? !indexHasIntegrityHashes(props.index)
    : false

  return (
    <section className='space-y-3'>
      <div className='flex flex-wrap items-center gap-2'>
        <h3 className='text-sm font-semibold'>
          {props.index?.name || props.source.name}
        </h3>
        {isOfficial ? (
          <Badge variant='secondary'>{t('Official')}</Badge>
        ) : (
          <Badge variant='destructive'>
            {t('Third-party — use at your own risk')}
          </Badge>
        )}
        {missingHashes && (
          <Badge variant='destructive'>
            <TriangleAlert aria-hidden='true' />
            {t('No integrity verification')}
          </Badge>
        )}
      </div>

      {batch && (
        <MarketplaceUpdatesDialog
          source={props.source}
          index={batch.index}
          updates={batch.updates}
          onClose={() => setBatch(null)}
        />
      )}
      {props.installedError && (
        <Alert variant='destructive'>
          <AlertTitle>
            {t('Could not load installed plugins. Refresh to retry.')}
          </AlertTitle>
        </Alert>
      )}
      {props.installed.map((item) => {
        const removed = findRevokedEntry(props.index, item.source_hash)
        return (
          removed && (
            <Alert variant='destructive' key={item.meta.key}>
              <TriangleAlert />
              <AlertTitle>
                {item.meta.key} v{item.meta.version} · {t('Revoked release')}
              </AlertTitle>
              <AlertDescription>
                {resolveLocalizedText(removed.reason, i18n.language)}
              </AlertDescription>
            </Alert>
          )
        )
      })}
      {props.isLoading && (
        <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3'>
          <Skeleton className='h-40 w-full' />
          <Skeleton className='h-40 w-full' />
          <Skeleton className='h-40 w-full' />
        </div>
      )}

      {props.error && (
        <Alert variant='destructive'>
          <TriangleAlert />
          <AlertTitle>{t('Could not load this source')}</AlertTitle>
          <AlertDescription>
            {t(
              'The index could not be fetched or parsed: {{message}}. The host may block cross-origin requests.',
              { message: props.error.message }
            )}
          </AlertDescription>
        </Alert>
      )}

      {props.index && props.index.plugins.length === 0 && (
        <p className='text-muted-foreground text-sm'>
          {t('This source lists no installable plugins.')}
        </p>
      )}

      {props.index &&
        props.index.plugins.length > 0 &&
        !props.installedError &&
        !props.isLoading && (
          <>
            <div className='flex flex-wrap items-center gap-2'>
              <Input
                type='search'
                className='min-w-40 flex-1'
                aria-label={t('Filter plugins...')}
                placeholder={t('Search by name, author, model or code')}
                value={term}
                onChange={(event) => setTerm(event.target.value)}
              />
              <div className='w-44'>
                <Combobox
                  aria-label={t('Plugin type')}
                  value={kind}
                  onValueChange={(value) => setKind(value || 'all')}
                  options={[
                    { value: 'all', label: t('All') },
                    { value: 'task', label: t('Task Plugin') },
                    { value: 'provider', label: t('Provider plugin') },
                    { value: 'request', label: t('Request plugins') },
                  ]}
                />
              </div>
              {updates.length > 0 && (
                <Button
                  size='sm'
                  onClick={() => {
                    if (props.index) setBatch({ index: props.index, updates })
                  }}
                >
                  {t('Batch update')} (
                  {updates.filter((row) => !row.skip).length})
                </Button>
              )}
            </div>
            {!matches.length && (
              <p className='text-muted-foreground text-sm'>
                {t('No results found.')}
              </p>
            )}
            <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 sm:gap-4 xl:grid-cols-3'>
              {matches.map((plugin) => {
                const installState = deriveInstallState(plugin, props.installed)
                return (
                  <MarketplacePluginCard
                    key={plugin.key}
                    plugin={plugin}
                    indexUrl={props.source.index_url}
                    installState={installState}
                    installed={props.installed.find(
                      (item) => item.meta.key === plugin.key
                    )}
                    onInstall={() =>
                      props.onInstall({
                        source: props.source,
                        installed: props.installed.find(
                          (item) => item.meta.key === plugin.key
                        ),
                        index: props.index,
                        plugin,
                        version: plugin.latest,
                        installState,
                      })
                    }
                  />
                )
              })}
            </div>
          </>
        )}
    </section>
  )
}

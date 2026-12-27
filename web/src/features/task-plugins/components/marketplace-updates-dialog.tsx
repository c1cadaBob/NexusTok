import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Progress } from '@/components/ui/progress'
import { Spinner } from '@/components/ui/spinner'

import { listTaskPlugins } from '../api'
import {
  getMarketplaceUpdates,
  deriveInstallState,
  type MarketplaceUpdate,
} from '../lib/marketplace'
import {
  fetchMarketplaceIndex,
  downloadMarketplaceVersion,
  submitMarketplaceVersion,
  invalidatePluginVersions,
} from '../lib/marketplace-install'
import { PluginSourceFetchError } from '../lib/plugin-url'
import type { MarketplaceIndex, MarketplaceSource } from '../types'
import {
  MarketplaceInstallDialog,
  type MarketplaceInstallTarget,
} from './marketplace-install-dialog'

type Result = { status: 'success' | 'failed' | 'skipped'; reason?: string }
type Props = {
  source: MarketplaceSource
  index: MarketplaceIndex
  updates: MarketplaceUpdate[]
  onClose: () => void
}

export function MarketplaceUpdatesDialog({
  source,
  index,
  updates,
  onClose,
}: Props) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const eligible = updates.filter((row) => !row.skip)
  const [selected, setSelected] = useState(() =>
    eligible.map((row) => row.plugin.key)
  )
  const [review, setReview] = useState<MarketplaceInstallTarget | null>(null)
  const [results, setResults] = useState<Map<string, Result>>(new Map())
  const [completed, setCompleted] = useState(0)
  const [running, setRunning] = useState('')
  const reasons: Record<NonNullable<MarketplaceUpdate['skip']>, string> = {
    revoked: t('Revoked release'),
    disabled: t('Disabled'),
    modified: t('Locally modified'),
    unverified: t('No integrity verification'),
    unavailable: t('Plugin not registered'),
    incompatible: t('Incompatible API version'),
    version: t('No verified upgrade path'),
    restricted: t('Restricted third-party plugin key'),
  }
  const batch = useMutation({
    mutationFn: async (rows: MarketplaceUpdate[]) => {
      // 确认时绕过缓存复查同一来源，任何变化都需要重新审核，不能改装另一版。
      const [fresh, installed] = await Promise.all([
        fetchMarketplaceIndex(source.index_url),
        listTaskPlugins(),
      ])
      const candidates = new Map(
        getMarketplaceUpdates(fresh, installed, source.index_url).map((row) => [
          row.plugin.key,
          row,
        ])
      )
      for (const row of rows) {
        const key = row.plugin.key
        setRunning(key)
        const next = candidates.get(key)
        let result: Result
        if (
          !next ||
          next.skip ||
          row.installed.source !== next.installed.source ||
          row.installed.meta.version !== next.installed.meta.version ||
          row.installed.source_hash !== next.installed.source_hash ||
          row.target.version !== next.target.version ||
          row.target.path !== next.target.path ||
          row.target.sha256?.toLowerCase() !== next.target.sha256?.toLowerCase()
        ) {
          result = {
            status: 'skipped',
            reason: next?.skip
              ? reasons[next.skip]
              : t('The version changed. Refresh and review it again.'),
          }
        } else {
          try {
            const file = await downloadMarketplaceVersion(
              source.index_url,
              next.plugin,
              next.target
            )
            await submitMarketplaceVersion(
              source,
              next.plugin,
              next.target,
              file,
              next.installed,
              fresh
            )
            result = { status: 'success' }
          } catch (error) {
            let reason =
              error instanceof Error
                ? error.message
                : t('Plugin installation failed')
            if (error instanceof PluginSourceFetchError) {
              reason =
                error.reason === 'too_large'
                  ? t('Plugin source exceeds the 1 MiB limit.')
                  : t(
                      'Could not fetch the plugin source from this browser. The host may block cross-origin requests or be unreachable.'
                    )
            }
            result = { status: 'failed', reason }
          }
        }
        setCompleted((value) => value + 1)
        setResults((previous) => new Map(previous).set(key, result))
      }
    },
    onSettled: (_data, _error, rows) => {
      setRunning('')
      invalidatePluginVersions(
        client,
        rows.map((row) => row.plugin.key)
      )
      void client.invalidateQueries({
        queryKey: ['task-plugin-marketplace', source.index_url],
      })
    },
  })
  const pending = batch.isPending
  const started = pending || results.size > 0
  const failed = eligible.filter(
    (row) => results.get(row.plugin.key)?.status === 'failed'
  )
  const actions = results.size
    ? failed
    : eligible.filter((row) => selected.includes(row.plugin.key))
  const succeeded = [...results.values()].filter(
    (result) => result.status === 'success'
  ).length
  let actionLabel = t('Update selected ({{count}})', { count: actions.length })
  if (results.size) actionLabel = t('Retry failed')
  if (pending) actionLabel = t('Updating...')
  const skipped =
    updates.length - eligible.length + results.size - failed.length - succeeded
  return (
    <Dialog
      open
      showCloseButton={!pending}
      onOpenChange={(open) => {
        if (!open && !pending) onClose()
      }}
      title={t('Batch update')}
      description={source.name}
      bodyClassName='space-y-3'
      footer={
        <>
          <Button variant='outline' disabled={pending} onClick={onClose}>
            {t('Close')}
          </Button>
          {(!results.size || failed.length > 0 || pending) && (
            <Button
              disabled={pending || !actions.length}
              onClick={() => {
                setCompleted(0)
                batch.mutate(actions)
              }}
            >
              {pending && <Spinner />}
              {actionLabel}
            </Button>
          )}
        </>
      }
    >
      <p className='text-muted-foreground text-sm'>
        {t(
          'Plugins can access channel credentials. Review the source and differences before installing.'
        )}
      </p>
      {!started && eligible.length > 0 && (
        <label className='flex items-center gap-2 text-sm'>
          <Checkbox
            checked={selected.length === eligible.length}
            indeterminate={
              selected.length > 0 && selected.length < eligible.length
            }
            onCheckedChange={(checked) =>
              setSelected(checked ? eligible.map((row) => row.plugin.key) : [])
            }
          />
          {t('Select all')}
        </label>
      )}
      {started && (
        <div aria-live='polite' className='space-y-2 text-sm'>
          <Progress
            aria-label={t('Progress')}
            value={
              pending
                ? (completed * 100) /
                  (batch.variables?.length || selected.length)
                : 100
            }
          />
          {t('Success')} {succeeded} · {t('Failed')} {failed.length} ·{' '}
          {t('Skipped')} {skipped}
        </div>
      )}
      {batch.error && (
        <p role='alert' className='text-destructive text-sm'>
          {batch.error.message}
        </p>
      )}
      <ul className='divide-y'>
        {updates.map((row) => {
          const key = row.plugin.key
          const result = results.get(key)
          const reason = row.skip ? reasons[row.skip] : result?.reason
          return (
            <li key={key} className='flex items-center gap-3 py-3 text-sm'>
              <Checkbox
                aria-label={key}
                disabled={started || !!row.skip}
                checked={selected.includes(key)}
                onCheckedChange={(checked) =>
                  setSelected((previous) =>
                    checked
                      ? [...previous, key]
                      : previous.filter((value) => value !== key)
                  )
                }
              />
              <div className='min-w-0 flex-1 space-y-1 wrap-anywhere'>
                <div className='font-medium'>
                  {row.plugin.name} · {key}
                </div>
                <div className='text-muted-foreground font-mono text-xs'>
                  {row.installed.meta.version} → {row.target.version}
                </div>
                {running === key && <Spinner />}
                {running !== key && result?.status === 'success' && (
                  <span>{t('Success')}</span>
                )}
                {running !== key && reason && (
                  <p
                    className={
                      result?.status === 'failed'
                        ? 'text-destructive'
                        : 'text-muted-foreground'
                    }
                  >
                    {result?.status === 'failed' ? t('Failed') : t('Skipped')} ·{' '}
                    {reason}
                  </p>
                )}
              </div>
              <Button
                size='sm'
                variant='outline'
                disabled={started}
                onClick={() =>
                  setReview({
                    source,
                    index,
                    installed: row.installed,
                    plugin: row.plugin,
                    version: row.target.version,
                    reviewOnly: true,
                    installState: deriveInstallState(row.plugin, [
                      row.installed,
                    ]),
                  })
                }
              >
                {t('Review')}
              </Button>
            </li>
          )
        })}
      </ul>
      <MarketplaceInstallDialog
        target={review}
        onOpenChange={(open) => {
          if (!open) setReview(null)
        }}
      />
    </Dialog>
  )
}

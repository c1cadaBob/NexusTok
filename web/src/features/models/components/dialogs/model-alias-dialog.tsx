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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ComboboxInput } from '@/components/ui/combobox-input'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'
import { getServerErrorMessage } from '@/lib/server-error-message'

import { modelsQueryKeys } from '../../lib/query-keys'
import {
  type AliasPreview,
  type AliasRule,
  type AliasSnapshot,
  canUndoAliases,
  editModelAliases,
  getAliasSnapshot,
  parseAliasLines,
  reverseAliases,
  suggestAliases,
} from '../../lib/upstream-model-alias'

type Props = {
  standard?: string
  upstream?: string
  channelId?: number
  keyId?: number
  discovered?: string[]
  onTest?: () => void
  onClose: () => void
}

type Proposal = { standard: string; upstream: string; selected: boolean }

export function ModelAliasDialog(props: Props) {
  const { t } = useTranslation()
  const { data, error, refetch } = useQuery({
    queryKey: [...modelsQueryKeys.all, 'aliases'],
    queryFn: getAliasSnapshot,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  })
  if (!data) {
    return (
      <Dialog
        open
        onOpenChange={(v) => !v && props.onClose()}
        title={t('Upstream aliases')}
      >
        {error ? (
          <ErrorState
            description={getServerErrorMessage(error)}
            onRetry={() => void refetch()}
          />
        ) : (
          <LoadingState />
        )}
      </Dialog>
    )
  }
  return (
    <AliasEditor
      {...props}
      snapshot={data}
      refresh={async () => {
        await refetch({ throwOnError: true })
      }}
    />
  )
}

function AliasEditor({
  standard = '',
  upstream = '',
  channelId,
  keyId,
  discovered,
  onClose,
  onTest,
  snapshot,
  refresh,
}: Props & { snapshot: AliasSnapshot; refresh: () => Promise<void> }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { catalog, priced } = snapshot
  const [channels, setChannels] = useState<string[]>(
    channelId ? [String(channelId)] : []
  )
  const [global, setGlobal] = useState(false)
  const [model, setModel] = useState(standard)
  const [text, setText] = useState(upstream)
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [suggestions, setSuggestions] = useState<Proposal[]>([])
  const [search, setSearch] = useState('')
  const [tab, setTab] = useState(channelId ? 'discover' : 'manual')
  const [preview, setPreview] = useState<{
    version: string
    changes: AliasRule[]
    rows: AliasPreview[]
  }>()
  const [undo, setUndo] = useState<{ version: string; changes: AliasRule[] }>()
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const scopes = global ? [0] : channels.map(Number)
  const channelOptions = catalog.channels.map((ch) => ({
    label: `#${ch.id} ${ch.name}`,
    value: String(ch.id),
  }))
  const modelOptions = useMemo(
    () =>
      Object.keys(catalog.models)
        .sort()
        .map((value) => ({ label: value, value })),
    [catalog.models]
  )
  const source = catalog.channels.find((ch) => ch.id === channelId)
  const key = source?.keys?.find((item) => item.key_id === keyId)
  const samples = catalog.channels.filter(
    (ch) => global || channels.includes(String(ch.id))
  )
  const names = [
    ...new Set(
      keyId
        ? (key?.models ?? [])
        : [
            ...(discovered ?? []),
            ...samples.flatMap((ch) =>
              ch.platform
                ? (ch.keys ?? []).flatMap((item) => item.models ?? [])
                : ch.models
            ),
          ]
    ),
  ].filter((name) => !Object.hasOwn(catalog.models, name))
  const rules = catalog.rules.filter(
    (rule) =>
      (!standard || rule.standard === standard) &&
      (!scopes.length ||
        scopes.includes(rule.channel_id) ||
        rule.channel_id === 0) &&
      (rule.upstream.includes(search) || rule.standard.includes(search))
  )
  const pairs =
    tab === 'manual'
      ? parseAliasLines(text, model)
      : suggestions.filter((row) => row.selected)
  const changes = pairs.flatMap(
    ({ upstream: raw, standard: target }, position) =>
      scopes.map((channel_id) => {
        const previous = catalog.rules.find(
          (rule) => rule.channel_id === channel_id && rule.upstream === raw
        )
        return {
          standard: target,
          upstream: raw,
          channel_id,
          position: previous?.position ?? catalog.rules.length + position,
          disabled: false,
        }
      })
  )
  const valid =
    changes.length > 0 &&
    changes.every(
      (item) => item.upstream && Object.hasOwn(catalog.models, item.standard)
    )

  async function review(items: AliasRule[], version = catalog.version) {
    setBusy(true)
    setNotice('')
    try {
      const rows = await editModelAliases(version, items, true)
      setPreview({ version, changes: items, rows })
    } catch (error) {
      setNotice(getServerErrorMessage(error, t('Operation failed')))
    } finally {
      setBusy(false)
    }
  }
  async function apply() {
    if (!preview || busy) return
    setBusy(true)
    try {
      const saved = await editModelAliases(
        preview.version,
        preview.changes,
        false
      )
      setPreview(undefined)
      setText('')
      setSuggestions([])
      setTab('rules')
      setSearch('')
      setUndo(undefined)
      setNotice('')
      toast.success(t('Saved successfully'))
      const updated = await getAliasSnapshot()
      client.setQueryData([...modelsQueryKeys.all, 'aliases'], updated)
      if (canUndoAliases(saved, updated.catalog.rules)) {
        setUndo({
          version: updated.catalog.version,
          changes: reverseAliases(saved),
        })
      }
      for (const queryKey of [
        modelsQueryKeys.lists(),
        modelsQueryKeys.missing(),
        ['channels'],
        ['upstream-keys'],
        ['pricing'],
        ['user-models'],
      ]) {
        void client.invalidateQueries({ queryKey })
      }
    } catch (error) {
      setPreview(undefined)
      setNotice(getServerErrorMessage(error, t('Operation failed')))
    } finally {
      setBusy(false)
    }
  }

  function generate() {
    const rows = from
      ? suggestAliases(names, catalog.models, from, to)
      : names.map((raw) => ({ upstream: raw, standard: model }))
    setSuggestions(
      rows.map((row) => ({ ...row, selected: Boolean(from && row.standard) }))
    )
    setSearch('')
  }

  function updateRow(row: Proposal, patch: Partial<Proposal>) {
    setSuggestions((items) =>
      items.map((item) => (item === row ? { ...item, ...patch } : item))
    )
  }
  const actionLabel = (rule: AliasRule) => {
    if (rule.remove) return t('Delete')
    return rule.disabled ? t('Disable') : t('Enable')
  }
  const scopeLabel = (id: number) => (id ? `#${id}` : t('Global'))
  const matches = suggestions.filter(
    (row) => row.upstream.includes(search) || row.standard.includes(search)
  )
  return (
    <Dialog
      open
      onOpenChange={(v) => !v && !busy && onClose()}
      title={t('Upstream aliases')}
      description={t(
        'Clients use the standard name. Each key uses its own upstream name.'
      )}
      contentClassName='sm:max-w-4xl'
      bodyClassName='space-y-4'
      footer={
        <>
          {undo && (
            <Button
              variant='outline'
              disabled={busy || undo.version !== catalog.version}
              onClick={() => void review(undo.changes, undo.version)}
            >
              {t('Undo last change')}
            </Button>
          )}
          {onTest && (
            <Button variant='outline' disabled={busy} onClick={onTest}>
              {t('Test Connection')}
            </Button>
          )}
          <Button variant='outline' disabled={busy} onClick={onClose}>
            {t('Close')}
          </Button>
          {tab !== 'rules' && (
            <Button
              disabled={!valid || busy}
              onClick={() => void review(changes)}
            >
              {t('Preview')} ({changes.length})
            </Button>
          )}
        </>
      }
    >
      <div className='space-y-2'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <Label htmlFor='alias-scope'>{t('Channels')}</Label>
          <Label>
            <Checkbox
              checked={global}
              onCheckedChange={(value) => {
                setGlobal(Boolean(value))
                if (!keyId) setSuggestions([])
              }}
            />
            {t('Include all current and future channels')}
          </Label>
        </div>
        {!global && (
          <MultiSelect
            id='alias-scope'
            options={channelOptions}
            selected={channels}
            onChange={(values) => {
              setChannels(values)
              if (!keyId) setSuggestions([])
            }}
            placeholder={t('Select channels')}
            maxVisibleChips={4}
          />
        )}
        {keyId && (
          <p className='text-muted-foreground text-sm'>
            {t(
              'Sample from key #{{id}}. Rules apply to the selected channels.',
              { id: keyId }
            )}{' '}
            ·{' '}
            {key?.last_sync_at
              ? new Date(key.last_sync_at * 1000).toLocaleString()
              : t('Not synced')}
          </p>
        )}
        {samples.some((ch) => ch.stale) || source?.stale ? (
          <p className='text-sm text-amber-600'>
            {t('Using the last successful snapshot')}
          </p>
        ) : null}
      </div>
      <Tabs
        value={tab}
        onValueChange={(value) => {
          setTab(value)
          setSearch('')
        }}
      >
        <TabsList className='w-full'>
          <TabsTrigger value='manual'>{t('Manual')}</TabsTrigger>
          <TabsTrigger value='discover'>{t('Link from snapshot')}</TabsTrigger>
          <TabsTrigger value='rules'>
            {t('Saved rules')} ({rules.length})
          </TabsTrigger>
        </TabsList>
        <TabsContent value='manual' className='space-y-3 pt-3'>
          <Label htmlFor='alias-model'>{t('Standard model')}</Label>
          <ComboboxInput
            id='alias-model'
            options={modelOptions}
            value={model}
            onValueChange={setModel}
            placeholder={t('Search models...')}
          />
          <Label htmlFor='alias-names'>
            {t(
              'One upstream name per line, or paste standard name and upstream name separated by a tab or comma.'
            )}
          </Label>
          <Textarea
            id='alias-names'
            className='min-h-32 font-mono'
            value={text}
            onChange={(event) => setText(event.target.value)}
          />
          {pairs.length > 0 && !valid && (
            <p className='text-muted-foreground text-sm'>
              {t('Choose a scope and an exact model for each name.')}
            </p>
          )}
        </TabsContent>
        <TabsContent value='discover' className='space-y-3 pt-3'>
          <div className='grid items-end gap-2 sm:grid-cols-[1fr_1fr_auto]'>
            <Label className='grid'>
              {t('Upstream prefix')}
              <Input
                value={from}
                onChange={(event) => {
                  setFrom(event.target.value)
                  setSuggestions([])
                }}
              />
            </Label>
            <Label className='grid'>
              {t('Standard prefix')}
              <Input
                value={to}
                onChange={(event) => {
                  setTo(event.target.value)
                  setSuggestions([])
                }}
              />
            </Label>
            <Button
              variant='outline'
              disabled={!names.length}
              onClick={generate}
            >
              {from ? t('Generate suggestions') : t('Show models')} (
              {names.length})
            </Button>
          </div>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Only the prefix is replaced. Versions and dates are preserved.'
            )}
          </p>
          {suggestions.length > 0 && (
            <>
              <Input
                aria-label={t('Search')}
                value={search}
                placeholder={t('Search models...')}
                onChange={(event) => setSearch(event.target.value)}
              />
              <div className='text-muted-foreground text-xs'>
                {t('Selected')} {pairs.length} / {suggestions.length} ·{' '}
                {t('Pending')}{' '}
                {suggestions.filter((row) => !row.standard).length}
              </div>
              {matches.map((row) => (
                <div
                  key={row.upstream}
                  className='grid items-center gap-2 border-b pb-2 sm:grid-cols-2'
                >
                  <Label className='min-w-0'>
                    <Checkbox
                      checked={row.selected}
                      disabled={!row.standard}
                      onCheckedChange={(v) =>
                        updateRow(row, { selected: Boolean(v) })
                      }
                    />
                    <span className='break-all'>{row.upstream}</span>
                  </Label>
                  <ComboboxInput
                    aria-label={row.upstream}
                    options={modelOptions}
                    value={row.standard}
                    placeholder={t('Standard model')}
                    onValueChange={(value) =>
                      updateRow(row, {
                        standard: value,
                        selected: Boolean(value),
                      })
                    }
                  />
                </div>
              ))}
            </>
          )}
        </TabsContent>
        <TabsContent value='rules' className='space-y-3 pt-3'>
          <Input
            aria-label={t('Search')}
            value={search}
            placeholder={t('Search models...')}
            onChange={(event) => setSearch(event.target.value)}
          />
          {!rules.length && (
            <p className='text-muted-foreground text-sm'>{t('No results')}</p>
          )}
          {rules.map((rule) => (
            <div
              key={`${rule.channel_id}/${rule.upstream}`}
              className='flex flex-wrap items-center gap-2 border-b pb-2 text-sm'
            >
              <span className='text-muted-foreground'>
                {scopeLabel(rule.channel_id)}
              </span>
              <span className='min-w-36 flex-1 break-all'>
                {rule.standard} → {rule.upstream}
              </span>
              <Label>
                {t('Order')}
                <Input
                  type='number'
                  min={0}
                  max={1000000}
                  className='w-20'
                  defaultValue={rule.position}
                  key={rule.position}
                  disabled={busy}
                  onBlur={(event) => {
                    const position = event.target.valueAsNumber
                    event.target.value = String(rule.position)
                    if (
                      Number.isInteger(position) &&
                      position !== rule.position
                    ) {
                      void review([{ ...rule, position }])
                    }
                  }}
                />
              </Label>
              <Button
                variant='outline'
                size='sm'
                disabled={busy}
                onClick={() =>
                  void review([{ ...rule, disabled: !rule.disabled }])
                }
              >
                {rule.disabled ? t('Enable') : t('Disable')}
              </Button>
              <Button
                variant='ghost'
                size='sm'
                disabled={busy}
                onClick={() => void review([{ ...rule, remove: true }])}
              >
                {t('Delete')}
              </Button>
            </div>
          ))}
        </TabsContent>
      </Tabs>
      {notice && (
        <div role='alert' className='text-destructive text-sm'>
          {notice}{' '}
          <Button
            variant='outline'
            size='sm'
            onClick={() =>
              void refresh()
                .then(() => setNotice(''))
                .catch(handleServerError)
            }
          >
            {t('Refresh')}
          </Button>
        </div>
      )}
      {preview && (
        <ConfirmDialog
          open
          onOpenChange={(v) => !v && !busy && setPreview(undefined)}
          title={t('Preview')}
          className='sm:max-w-2xl'
          confirmText={t('Apply')}
          isLoading={busy}
          handleConfirm={() => void apply()}
          desc={
            <div className='max-h-[60vh] space-y-3 overflow-auto text-sm'>
              <p>
                {t(
                  'Snapshot matches only. Routing also checks group, health and credentials.'
                )}
              </p>
              {preview.rows.map((item) => (
                <div
                  key={`${item.channel_id}/${item.upstream}`}
                  className='space-y-1 border-b pb-2 break-all'
                >
                  <strong>
                    {scopeLabel(item.channel_id)} · {item.standard} →{' '}
                    {item.upstream}
                  </strong>
                  <div>
                    {actionLabel(item)} · {t('Order')} {item.position} ·{' '}
                    {priced[item.standard] ? t('Priced') : t('Unpriced')}
                  </div>
                  <div>
                    {t('Matches')} {item.hits} · {t('Restricted')}{' '}
                    {item.restricted} ·{' '}
                    {item.targets?.join(', ') || t('No available source')}
                  </div>
                  {item.lost_source && (
                    <div className='text-destructive'>
                      {t('This model will lose its last source.')}
                    </div>
                  )}
                </div>
              ))}
            </div>
          }
        />
      )}
    </Dialog>
  )
}

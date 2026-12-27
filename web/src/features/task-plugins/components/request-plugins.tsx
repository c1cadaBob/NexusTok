import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { nanoid } from 'nanoid'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { JsonCodeEditor } from '@/components/json-code-editor'
import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { handleServerError } from '@/lib/handle-server-error'

import { getRequestPluginInstances, saveRequestPluginInstances } from '../api'
import type { RequestPluginInstance, TaskPluginListItem } from '../types'

type Draft = Omit<RequestPluginInstance, 'config'> & { config: string }

const queryKey = ['request-plugin-instances']

export function RequestPlugins({ plugins }: { plugins: TaskPluginListItem[] }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, isError, refetch } = useQuery({
    queryKey,
    queryFn: getRequestPluginInstances,
  })
  const [draft, setDraft] = useState<Draft[] | null>(null)
  const [selected, setSelected] = useState('')
  const available = plugins.filter(
    (p) => p.meta.requestHooks?.length && p.enabled
  )
  const plugin = available.find((p) => p.meta.key === selected)?.meta
  const items =
    draft ??
    (data ?? []).map((i) => ({
      ...i,
      config: JSON.stringify(i.config, null, 2),
    }))
  const save = useMutation({
    mutationFn: saveRequestPluginInstances,
    onError: (error) => handleServerError(error),
    onSuccess: (list) => {
      client.setQueryData(queryKey, list)
      void client.invalidateQueries({ queryKey: ['request-plugin-options'] })
      setDraft(null)
      toast.success(t('Saved successfully'))
    },
  })
  function submit() {
    try {
      save.mutate(items.map((i) => ({ ...i, config: JSON.parse(i.config) })))
    } catch {
      toast.error(t('Invalid JSON'))
    }
  }
  function add() {
    if (!plugin) return
    let n = 1
    while (items.some((i) => i.name === `${plugin.name} ${n}`)) n++
    const id = `req-${nanoid()}`
    setDraft([
      ...items,
      {
        id,
        name: `${plugin.name} ${n}`,
        plugin: plugin.key,
        enabled: false,
        global: false,
        models: [],
        groups: [],
        config: '{}',
      },
    ])
  }
  function move(index: number, offset: number) {
    const next = [...items]
    const [current] = next.splice(index, 1)
    next.splice(index + offset, 0, current)
    setDraft(next)
  }
  if (isError) {
    return (
      <Button variant='outline' onClick={() => void refetch()}>
        {t('Retry')}
      </Button>
    )
  }
  return (
    <div className='flex h-full min-h-0 flex-col gap-3'>
      <div className='flex flex-wrap items-center gap-2'>
        <Combobox
          className='w-full sm:w-72'
          value={selected}
          onValueChange={(key) => setSelected(key ?? '')}
          placeholder={t('Select plugin')}
          options={available.map(({ meta }) => ({
            value: meta.key,
            label: `${meta.name} (${meta.key})`,
          }))}
        />
        <Button
          variant='outline'
          disabled={!data || !plugin || save.isPending}
          onClick={add}
        >
          <Plus />
          {t('Add instance')}
        </Button>
        <div className='ml-auto flex gap-2'>
          <Button
            variant='ghost'
            disabled={!draft || save.isPending}
            onClick={() => setDraft(null)}
          >
            {t('Reset')}
          </Button>
          <Button disabled={!draft || save.isPending} onClick={submit}>
            {t('Save')}
          </Button>
        </div>
      </div>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Each enabled instance runs once per stage. Global and approved scopes run first, then groups and channel bindings.'
        )}
      </p>
      <div className='min-h-0 flex-1 space-y-3 overflow-y-auto pb-4'>
        {!items.length && (
          <p className='text-muted-foreground py-12 text-center text-sm'>
            {data ? t('No request plugin instances') : t('Loading...')}
          </p>
        )}
        {items.map((item, index) => {
          const meta = plugins.find((p) => p.meta.key === item.plugin)?.meta
          const scope = meta?.scope
          const update = (patch: Partial<Draft>) =>
            setDraft(
              items.map((i) => (i.id === item.id ? { ...i, ...patch } : i))
            )
          return (
            <fieldset
              disabled={save.isPending}
              className='min-w-0 space-y-3 rounded-lg border p-4'
              key={item.id}
            >
              <div className='flex flex-wrap items-center gap-2'>
                <Input
                  aria-label={t('Name')}
                  className='max-w-xs'
                  value={item.name}
                  onChange={(e) => update({ name: e.target.value })}
                />
                <span className='text-muted-foreground text-xs break-all'>
                  {item.id} ·{' '}
                  {meta?.requestHooks?.join(' → ') || t('Unavailable')}
                </span>
                <div className='ml-auto flex items-center gap-1'>
                  <Label>
                    <Switch
                      checked={item.enabled}
                      onCheckedChange={(enabled) => update({ enabled })}
                    />
                    {t('Enabled')}
                  </Label>
                  <Button
                    size='icon-sm'
                    variant='ghost'
                    aria-label={t('Move up')}
                    disabled={!index}
                    onClick={() => move(index, -1)}
                  >
                    <ArrowUp />
                  </Button>
                  <Button
                    size='icon-sm'
                    variant='ghost'
                    aria-label={t('Move down')}
                    disabled={index === items.length - 1}
                    onClick={() => move(index, 1)}
                  >
                    <ArrowDown />
                  </Button>
                  <Button
                    size='icon-sm'
                    variant='ghost'
                    aria-label={t('Delete')}
                    onClick={() =>
                      setDraft(items.filter((i) => i.id !== item.id))
                    }
                  >
                    <Trash2 />
                  </Button>
                </div>
              </div>
              {(scope || item.plugin_scope) && (
                <div className='space-y-1 text-xs break-all'>
                  <Label>
                    <Switch
                      checked={!!item.plugin_scope}
                      onCheckedChange={(checked) =>
                        update({
                          plugin_scope:
                            checked && scope
                              ? {
                                  models: scope.models ?? [],
                                  channel_types: scope.channelTypes ?? [],
                                }
                              : undefined,
                          global: false,
                          groups: [],
                          models: [],
                        })
                      }
                    />
                    {t('Approve plugin scope')}
                  </Label>
                  <p>
                    {t('Declared scope')} · {JSON.stringify(scope ?? {})}
                  </p>
                  {item.plugin_scope && (
                    <p>
                      {t('Approved scope')} ·{' '}
                      {JSON.stringify(item.plugin_scope)}
                    </p>
                  )}
                </div>
              )}
              {!item.plugin_scope && (
                <>
                  <Label>
                    <Switch
                      checked={item.global}
                      onCheckedChange={(global) =>
                        update({ global, groups: [] })
                      }
                    />
                    {t('Global')}
                  </Label>
                  <div className='grid gap-2 md:grid-cols-2'>
                    {!item.global && (
                      <MultiSelect
                        options={[]}
                        allowCreate
                        selected={item.groups}
                        onChange={(groups) => update({ groups })}
                        placeholder={t('Groups or bind in channel settings')}
                      />
                    )}
                    <MultiSelect
                      options={[]}
                      allowCreate
                      selected={item.models}
                      onChange={(models) => update({ models })}
                      placeholder={t('Models or re: patterns (empty for all)')}
                    />
                  </div>
                </>
              )}
              {(meta?.configSchema || item.config !== '{}') && (
                <details>
                  <summary className='cursor-pointer text-sm'>
                    {t('Plugin configuration')}
                  </summary>
                  {meta?.configSchema && (
                    <pre className='text-muted-foreground my-2 max-h-40 overflow-auto text-xs whitespace-pre-wrap'>
                      {JSON.stringify(meta.configSchema, null, 2)}
                    </pre>
                  )}
                  <JsonCodeEditor
                    ariaLabel={t('Plugin configuration')}
                    value={item.config}
                    onChange={(config) => update({ config })}
                    disabled={save.isPending}
                  />
                </details>
              )}
            </fieldset>
          )
        })}
      </div>
    </div>
  )
}

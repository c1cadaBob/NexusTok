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
import { ChevronDown } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { formatTimestampToDate } from '@/lib/format'

import { syncTopicLabel } from '../node-sync'
import type { NodeSyncStatus, NodeSyncTopicState } from '../types'

type NodeSyncIndicatorProps = {
  topics: NodeSyncStatus['topics']
  node?: NodeSyncStatus['nodes'][number]
}

function topicStatus(
  state?: NodeSyncTopicState
): 'failed' | 'missing' | 'synced' | 'pending' {
  if (state?.error) return 'failed'
  if (!state?.applied_at) return 'missing'
  return state.synced ? 'synced' : 'pending'
}

export function NodeSyncIndicator({ topics, node }: NodeSyncIndicatorProps) {
  const { t } = useTranslation()
  if (!node || !topics.length) {
    return <span className='text-muted-foreground text-xs'>{t('Unknown')}</span>
  }
  const labels = {
    failed: t('Reload failed, retrying'),
    missing: t('Not reported'),
    pending: t('Pending'),
    synced: t('Synced'),
    stale: t('stale'),
  }
  const entries = topics.map((topic) => {
    const state = node.topics[topic.topic]
    return { topic, state, status: topicStatus(state) }
  })
  const hasError = entries.some((entry) => entry.status === 'failed')
  const incomplete = entries.find((entry) => entry.status !== 'synced')
  let status: keyof typeof labels = incomplete?.status ?? 'synced'
  if (hasError) status = 'failed'
  if (!node.online) status = 'stale'
  const variants = {
    failed: 'destructive',
    synced: 'secondary',
    pending: 'outline',
    missing: 'outline',
    stale: 'outline',
  } as const
  return (
    <Popover>
      <PopoverTrigger className='inline-flex rounded-full focus-visible:ring-2 focus-visible:outline-none'>
        <Badge variant={variants[status]}>
          {labels[status]}
          <ChevronDown className='size-3' aria-hidden='true' />
        </Badge>
      </PopoverTrigger>
      <PopoverContent
        align='start'
        className='max-h-[min(75dvh,var(--available-height))] w-96 max-w-[calc(100vw-2rem)] overflow-y-auto'
      >
        <PopoverHeader>
          <PopoverTitle className='break-all'>
            {t('Sync status')} · {node.node_name}
          </PopoverTitle>
          <PopoverDescription>
            {t('Applied version / latest version')}
          </PopoverDescription>
        </PopoverHeader>
        <ul className='divide-y text-xs'>
          {entries.map(({ topic, state, status }) => (
            <li key={topic.topic} className='space-y-1 py-2'>
              <div className='flex items-baseline justify-between gap-2'>
                <span className='font-medium'>
                  {syncTopicLabel(t, topic.topic)}
                </span>
                <span className='shrink-0 tabular-nums'>
                  {state?.applied_at ? state.revision : '–'} / {topic.revision}
                </span>
              </div>
              <div className='flex flex-wrap justify-between gap-x-2'>
                <span
                  className={
                    status === 'failed'
                      ? 'text-destructive'
                      : 'text-muted-foreground'
                  }
                >
                  {labels[status]}
                </span>
                {!!state?.applied_at && (
                  <time className='text-muted-foreground'>
                    {formatTimestampToDate(state.applied_at)}
                  </time>
                )}
              </div>
              {topic.updated_at > 0 && (
                <div className='text-muted-foreground break-all'>
                  {t('Source')} · {topic.updated_by || '–'} ·{' '}
                  {formatTimestampToDate(topic.updated_at)}
                </div>
              )}
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  )
}

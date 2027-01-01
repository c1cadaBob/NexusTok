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
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export type AliasRule = {
  standard: string
  upstream: string
  channel_id: number
  position: number
  disabled: boolean
  remove?: boolean
}

export type AliasPreview = AliasRule & {
  previous?: AliasRule
  hits: number
  restricted: number
  targets?: string[]
  lost_source: boolean
}

export type AliasSnapshot = {
  catalog: {
    version: string
    models: Record<string, number>
    channels: {
      id: number
      name: string
      models: string[]
      stale?: boolean
      platform?: boolean
      can_rewrite: boolean
      keys?: { key_id: number; models: string[]; last_sync_at: number }[]
    }[]
    rules: AliasRule[]
  }
  priced: Record<string, boolean>
}

type Result<T> = { success: boolean; data: T; message?: string }

export async function getAliasSnapshot() {
  const response = await api.get<Result<AliasSnapshot>>('/api/models/aliases')
  return requireServerSuccess(response.data).data
}

export async function editModelAliases(
  version: string,
  changes: AliasRule[],
  preview: boolean
) {
  const response = await api.post<Result<AliasPreview[]>>(
    '/api/models/aliases',
    { version, changes, preview }
  )
  return requireServerSuccess(response.data).data
}

export function suggestAliases(
  names: string[],
  models: Record<string, number>,
  from: string,
  to: string
) {
  if (!from) return []
  return [...new Set(names)]
    .filter((name) => name.startsWith(from))
    .map((upstream) => {
      const candidate = to + upstream.slice(from.length)
      const standard =
        Object.hasOwn(models, candidate) && candidate !== upstream
          ? candidate
          : ''
      return { upstream, standard }
    })
}

export function parseAliasLines(text: string, standard: string) {
  return text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
    .map((line) => {
      const parts = line.split(/[,，\t]/).map((part) => part.trim())
      if (parts.length === 1) return { standard, upstream: line }
      if (parts.length === 2) return { standard: parts[0], upstream: parts[1] }
      return { standard: '', upstream: line }
    })
}

// 保存与刷新之间其他管理员可能已改动同一条规则。只有当前值仍与保存结果相同才允许撤销。
export function canUndoAliases(saved: AliasPreview[], rules: AliasRule[]) {
  const current = new Map(
    rules.map((rule) => [`${rule.channel_id}/${rule.upstream}`, rule])
  )
  return saved.every((item) => {
    const rule = current.get(`${item.channel_id}/${item.upstream}`)
    if (item.remove) return !rule
    return (
      rule?.standard === item.standard &&
      rule.position === item.position &&
      rule.disabled === item.disabled
    )
  })
}

// 撤销也重新预览并校验保存后的版本，不能覆盖其他管理员的新变更。
export function reverseAliases(changes: AliasPreview[]): AliasRule[] {
  return changes.map(
    ({ previous, standard, upstream, channel_id, position, disabled }) =>
      previous ?? {
        standard,
        upstream,
        channel_id,
        position,
        disabled,
        remove: true,
      }
  )
}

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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, it, expect, vi } from 'vitest'

import { api } from '@/lib/api'

import { ModelAliasDialog } from '../components/dialogs/model-alias-dialog'
import {
  canUndoAliases,
  parseAliasLines,
  reverseAliases,
  suggestAliases,
} from '../lib/upstream-model-alias'

const models = { 'deepseek-v4-flash': 1, 'deepseek-v4-pro': 2 }
const names = [
  'dicksuck-v4-flash',
  'dicksuck-v4-pro',
  'dicksuck-v4-flash-0731',
  'dicksuck-v4.1-flash',
  'dicksuck-v4.1-flash-1017',
]
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('上游别名', () => {
  it('只替换开头一次，保留厂商路径、日期和版本', () => {
    const rows = suggestAliases(
      [...names, names[0], 'vendor/dicksuck-v4-pro', 'Dicksuck-v4-pro'],
      models,
      'dicksuck-',
      'deepseek-'
    )
    expect(rows.map((row) => row.standard)).toEqual([
      ...Object.keys(models),
      '',
      '',
      '',
    ])
    expect(rows.map((row) => row.upstream)).toEqual(names)
    expect(
      parseAliasLines('模型A\t厂商/模型a\r\n模型B,模型b\n模型c', '模型C')
    ).toEqual([
      { standard: '模型A', upstream: '厂商/模型a' },
      { standard: '模型B', upstream: '模型b' },
      { standard: '模型C', upstream: '模型c' },
    ])
  })
  it('从 #108 快照只预览两条精确名称，确认后才提交并可以撤销', async () => {
    const catalog = {
      version: 'v1',
      models,
      channels: [
        {
          id: 12,
          name: '测试',
          keys: [{ key_id: 108, models: names, last_sync_at: 123 }],
          platform: true,
          stale: true,
        },
      ],
      rules: [],
    }
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: { catalog, priced: {} } },
    })
    const changes = Object.keys(models).map((standard, position) => ({
      standard,
      position,
      upstream: names[position],
      disabled: false,
      channel_id: 12,
    }))
    const rows = changes.map((item) => ({
      ...item,
      hits: 1,
      restricted: 0,
      lost_source: false,
      targets: [item.upstream],
    }))
    expect(canUndoAliases(rows, changes)).toBe(true)
    expect(
      canUndoAliases(rows, [changes[0], { ...changes[1], position: 5 }])
    ).toBe(false)
    expect(canUndoAliases(rows, [changes[0]])).toBe(false)
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValue({ data: { success: true, data: rows } })
    const client = new QueryClient()
    render(
      <QueryClientProvider client={client}>
        <ModelAliasDialog channelId={12} keyId={108} onClose={vi.fn()} />
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.type(
      await screen.findByLabelText('Upstream prefix'),
      'dicksuck-'
    )
    await user.type(screen.getByLabelText('Standard prefix'), 'deepseek-')
    await user.click(
      screen.getByRole('button', { name: /Generate suggestions/ })
    )
    expect(get).toHaveBeenCalledExactlyOnceWith('/api/models/aliases')
    expect(post).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Preview (2)' }))
    expect(post).toHaveBeenCalledExactlyOnceWith('/api/models/aliases', {
      version: 'v1',
      preview: true,
      changes,
    })
    get.mockResolvedValue({
      data: {
        success: true,
        data: {
          catalog: { ...catalog, rules: changes, version: 'v2' },
          priced: {},
        },
      },
    })
    await user.click(await screen.findByRole('button', { name: 'Apply' }))
    expect(post).toHaveBeenNthCalledWith(2, '/api/models/aliases', {
      version: 'v1',
      preview: false,
      changes,
    })
    await user.click(
      await screen.findByRole('button', { name: 'Undo last change' })
    )
    await waitFor(() =>
      expect(post).toHaveBeenNthCalledWith(3, '/api/models/aliases', {
        version: 'v2',
        preview: true,
        changes: reverseAliases(rows),
      })
    )
    expect(reverseAliases(rows).every((row) => row.remove)).toBe(true)
  })
})

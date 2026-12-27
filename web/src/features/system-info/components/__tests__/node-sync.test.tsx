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
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SystemInstancesPanel } from '../system-instances-panel'
import { SystemTasksPanel } from '../system-tasks-panel'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

function renderPanel(panel: React.ReactNode) {
  const client = new QueryClient()
  render(<QueryClientProvider client={client}>{panel}</QueryClientProvider>)
}

const instances = {
  data: {
    success: true,
    data: [
      {
        node_name: 'worker-a',
        status: 'online',
        started_at: 123,
        last_seen_at: 124,
      },
    ],
  },
}
const topic = {
  topic: 'options',
  revision: 8,
  updated_at: 123,
  updated_by: 'master-a',
}
const current = { synced: true, revision: 8, applied_at: 124 }

describe('实例配置同步', () => {
  afterEach(() => {
    cleanup()
    vi.resetAllMocks()
  })

  it.each([
    [current, 'Synced'],
    [{ ...current, synced: false, revision: 5 }, 'Pending'],
    [
      { ...current, synced: false, revision: 5, error: 'reload_failed' },
      'Reload failed, retrying',
    ],
    [undefined, 'Not reported'],
  ] as const)('节点上报 %j 时展示 %s 和来源', async (state, label) => {
    const user = userEvent.setup()
    vi.mocked(api.get).mockImplementation(async (path) =>
      path === '/api/system-info/instances'
        ? instances
        : {
            data: {
              success: true,
              data: {
                topics: [topic],
                nodes: [
                  {
                    node_name: 'worker-a',
                    online: true,
                    topics: { options: state },
                  },
                ],
              },
            },
          }
    )
    renderPanel(<SystemInstancesPanel />)
    await user.click(await screen.findByRole('button', { name: label }))
    const panel = within(await screen.findByRole('dialog'))
    expect(panel.getByText('System Settings')).toBeVisible()
    expect(panel.getByText(/master-a/)).toBeVisible()
    expect(panel.getByText(`${state?.revision ?? '–'} / 8`)).toBeVisible()
  })
  it('状态请求失败后保留实例并显示未知', async () => {
    vi.mocked(api.get).mockImplementation(async (path) =>
      path === '/api/system-info/instances'
        ? instances
        : Promise.reject(new Error('unavailable'))
    )
    renderPanel(<SystemInstancesPanel />)
    expect(await screen.findByText('worker-a')).toBeVisible()
    expect(await screen.findByText('Unknown')).toBeVisible()
    expect(screen.queryByText('Synced')).toBeNull()
  })
  it('清理任务展示删除数，加载失败的同步任务展示重试提示', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: [
          {
            task_id: 'cleanup',
            type: 'system_task_cleanup',
            status: 'succeeded',
            updated_at: 123,
            result: { deleted_count: 17 },
          },
          {
            task_id: 'sync',
            type: 'sync_channels',
            status: 'pending',
            updated_at: 125,
            error: 'reload_failed',
          },
        ],
      },
    })
    renderPanel(<SystemTasksPanel />)
    expect(await screen.findByText('System task cleanup')).toBeVisible()
    expect(screen.getByText(/17/)).toBeVisible()
    expect(screen.getByText('Reload failed, retrying')).toBeVisible()
    expect(screen.getByText(/Sync Channels/)).toBeVisible()
  })
})

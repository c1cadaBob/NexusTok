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
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { LogSettingsSection } from '../log-settings-section'

vi.mock('@/lib/api', () => ({
  api: {
    get: vi.fn().mockResolvedValue({ data: { success: true, data: null } }),
    put: vi.fn().mockResolvedValue({ data: { success: true } }),
  },
}))

describe('系统任务历史保留', () => {
  beforeEach(() => {
    const client = new QueryClient()
    const actions = document.createElement('div')
    document.body.append(actions)
    render(
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actions}>
          <LogSettingsSection defaultEnabled defaultRetentionDays={30} />
        </SettingsPageProvider>
      </QueryClientProvider>
    )
    return () => {
      actions.remove()
      client.clear()
    }
  })
  afterEach(() => {
    cleanup()
    vi.clearAllMocks()
  })
  it('只调整保留天数时不写入日志开关', async () => {
    const input = screen.getByRole('spinbutton', {
      name: 'System task retention (days)',
    })
    expect(input).toHaveValue(30)
    fireEvent.change(input, { target: { value: '14' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save log settings' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'system_task_setting.retention_days',
        value: '14',
      })
    )
    expect(api.put).toHaveBeenCalledTimes(1)
  })
  it.each(['0', '1.5', '2147483648'])(
    '输入 %s 时提示天数无效并阻止保存',
    async (value) => {
      const input = screen.getByRole('spinbutton', {
        name: 'System task retention (days)',
      })
      fireEvent.change(input, { target: { value } })
      fireEvent.click(screen.getByRole('button', { name: 'Save log settings' }))
      await waitFor(() => expect(input).toHaveAttribute('aria-invalid', 'true'))
      expect(api.put).not.toHaveBeenCalled()
    }
  )
})

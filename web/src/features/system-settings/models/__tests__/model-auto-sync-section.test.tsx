import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ModelAutoSyncSection } from '../model-auto-sync-section'

afterEach(() => {
  vi.restoreAllMocks()
})

test('可单独启用模型资料同步，校验两个间隔后一次保存全部设置', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const actions = document.createElement('div')
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <ModelAutoSyncSection value='' />
      </SettingsPageProvider>
    </QueryClientProvider>
  )

  const save = within(actions).getByRole('button', { name: 'Save Changes' })
  const metadata = screen.getByRole('switch', {
    name: 'Automatically sync model metadata',
  })
  const pricing = screen.getByRole('switch', {
    name: 'Automatically sync model pricing',
  })
  const metadataMinutes = screen.getByRole('spinbutton', {
    name: 'Metadata sync interval (minutes)',
  })
  const pricingMinutes = screen.getByRole('spinbutton', {
    name: 'Pricing sync interval (minutes)',
  })
  expect(save).toBeDisabled()
  expect(metadata).not.toBeChecked()
  expect(pricing).not.toBeChecked()
  expect(metadataMinutes).toHaveValue(1440)
  expect(pricingMinutes).toHaveValue(1440)

  fireEvent.click(metadata)
  fireEvent.change(metadataMinutes, { target: { value: '0' } })
  fireEvent.change(pricingMinutes, { target: { value: '1.5' } })
  fireEvent.click(save)
  await waitFor(() => expect(screen.getAllByRole('alert')).toHaveLength(2))
  expect(put).not.toHaveBeenCalled()

  fireEvent.change(metadataMinutes, { target: { value: '60' } })
  fireEvent.change(pricingMinutes, { target: { value: '180' } })
  fireEvent.click(save)
  await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
  expect(put).toHaveBeenCalledWith('/api/option/', {
    key: 'ModelAutoSync',
    value: JSON.stringify({
      metadata_enabled: true,
      metadata_minutes: 60,
      locale: 'zh',
      pricing_enabled: false,
      pricing_minutes: 180,
    }),
  })
  await waitFor(() => expect(save).toBeDisabled())
  client.clear()
})

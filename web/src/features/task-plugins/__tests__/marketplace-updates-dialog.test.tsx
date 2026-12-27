import { createHash, webcrypto } from 'node:crypto'

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { MarketplacePanel } from '../components/marketplace-panel'
import { DEFAULT_MARKETPLACE_INDEX_URL } from '../lib/marketplace'

const api = vi.hoisted(() => ({
  listTaskPlugins: vi.fn(),
  installMarketplacePlugin: vi.fn(),
  listMarketplaceSources: vi.fn(),
  updateMarketplaceSources: vi.fn(),
  getTaskPlugin: vi.fn(),
}))
vi.mock('../api', () => api)
const hash = (source: string) =>
  createHash('sha256').update(source).digest('hex')
const keys = ['one', 'two', 'three', 'four', 'five']
const client = new QueryClient({
  defaultOptions: {
    queries: { retry: false, staleTime: Infinity },
    mutations: { retry: false },
  },
})
afterEach(() => {
  client.clear()
  vi.unstubAllGlobals()
  vi.resetAllMocks()
})

async function openBatch() {
  vi.stubGlobal('crypto', webcrypto)
  const installed = keys.map((key) => ({
    meta: { key, version: '1.0.0' },
    source_hash: hash('old'),
    enabled: true,
    active: true,
    source: 'override',
    runtime_status: 'registered',
  }))
  const index = {
    indexVersion: 1,
    name: 'site',
    plugins: keys.map((key) => ({
      name: key,
      key,
      latest: '2.0.0',
      versions: [
        { version: '1.0.0', path: 'old.js', sha256: hash('old') },
        { version: '2.0.0', path: `${key}.js`, sha256: hash(key) },
      ],
    })),
  }
  const downloads: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url === DEFAULT_MARKETPLACE_INDEX_URL) {
        return new Response(JSON.stringify(index))
      }
      const key = url.split('/').at(-1)?.split('.')[0] ?? ''
      downloads.push(key)
      return new Response(key)
    })
  )
  api.listMarketplaceSources.mockResolvedValue([
    { name: 'Official', index_url: DEFAULT_MARKETPLACE_INDEX_URL },
  ])
  api.listTaskPlugins.mockImplementation(async () => structuredClone(installed))
  api.installMarketplacePlugin.mockImplementation(
    async ({ marketplaceKey: key }) => ({
      meta: { key, version: '2.0.0' },
      plugin: { active: true },
    })
  )
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <MarketplacePanel />
    </QueryClientProvider>
  )
  await user.click(
    await screen.findByRole('button', { name: 'Batch update (5)' })
  )
  const panel = within(
    await screen.findByRole('dialog', { name: 'Batch update' })
  )
  return { user, panel, index, installed, downloads }
}

test('确认前来源和本地状态变化时跳过，失败隔离并仅重试失败项', async () => {
  const { user, panel, index, installed, downloads } = await openBatch()
  index.plugins[0].versions[1].sha256 = hash('changed')
  installed[1].source_hash = hash('modified')
  await user.click(panel.getByRole('checkbox', { name: 'five' }))
  api.installMarketplacePlugin.mockRejectedValueOnce(new Error('保存失败'))
  await user.click(panel.getByRole('button', { name: 'Update selected (4)' }))
  await waitFor(() =>
    expect(panel.getByRole('button', { name: 'Retry failed' })).toBeEnabled()
  )
  expect(panel.getByText(/保存失败/)).toBeVisible()
  expect(panel.getByText(/Locally modified/)).toBeVisible()
  expect(panel.getByText(/The version changed/)).toBeVisible()
  expect(downloads).toEqual(['four', 'three'])
  expect(api.installMarketplacePlugin).toHaveBeenCalledWith(
    expect.objectContaining({
      marketplaceKey: 'three',
      marketplaceCurrent: {
        source: 'override',
        version: '1.0.0',
        source_hash: hash('old'),
        enabled: true,
      },
      sourceSha256: hash('three'),
    })
  )
  await user.click(panel.getByRole('button', { name: 'Retry failed' }))
  await waitFor(() => expect(panel.queryByText(/保存失败/)).toBeNull())
  expect(downloads).toEqual(['four', 'three', 'four'])
})
test('复查失败时整批不提交，重新确认后只处理勾选项', async () => {
  const { user, panel, downloads } = await openBatch()
  await user.click(panel.getByRole('checkbox', { name: 'Select all' }))
  expect(
    panel.getByRole('button', { name: 'Update selected (0)' })
  ).toBeDisabled()
  await user.click(panel.getByRole('checkbox', { name: 'one' }))
  api.listTaskPlugins.mockRejectedValueOnce(new Error('未取得当前状态'))
  await user.click(panel.getByRole('button', { name: 'Update selected (1)' }))
  expect(await panel.findByText('未取得当前状态')).toBeVisible()
  expect(downloads).toEqual([])
  expect(api.installMarketplacePlugin).not.toHaveBeenCalled()
  await user.click(panel.getByRole('button', { name: 'Update selected (1)' }))
  await waitFor(() =>
    expect(api.installMarketplacePlugin).toHaveBeenCalledTimes(1)
  )
  expect(downloads).toEqual(['one'])
})

test('筛选后只更新可见的插件', async () => {
  const { user, downloads } = await openBatch()
  await user.keyboard('{Escape}')
  await user.type(
    screen.getByRole('searchbox', { name: 'Filter plugins...' }),
    'two'
  )
  await user.click(screen.getByRole('button', { name: 'Batch update (1)' }))
  await user.click(screen.getByRole('button', { name: 'Update selected (1)' }))
  await waitFor(() =>
    expect(api.installMarketplacePlugin).toHaveBeenCalledTimes(1)
  )
  expect(downloads).toEqual(['two'])
})

import type { QueryClient } from '@tanstack/react-query'
import i18next from 'i18next'

import { installMarketplacePlugin } from '../api'
import type {
  MarketplaceIndex,
  MarketplaceIndexVersion,
  MarketplacePlugin,
  MarketplaceSource,
  TaskPluginListItem,
} from '../types'
import {
  findMarketplaceVersion,
  findRevokedEntry,
  isCompatibleVersion,
  parseMarketplaceIndex,
  resolvePluginSourceUrl,
} from './marketplace'
import { fetchPluginIconDataUri } from './plugin-icon-file'
import { computeSourceSha256, fetchPluginSourceText } from './plugin-url'

// 市场请求只从浏览器发出，禁止附带本站凭据、来源页和自动跟随重定向。
export const marketplaceFetch: typeof fetch = (url) =>
  fetch(url, {
    cache: 'no-store',
    credentials: 'omit',
    redirect: 'error',
    referrerPolicy: 'no-referrer',
    signal: AbortSignal.timeout(30000),
  })

export async function fetchMarketplaceIndex(
  indexUrl: string
): Promise<MarketplaceIndex> {
  const response = await marketplaceFetch(indexUrl)
  if (!response.ok) {
    throw new Error(
      i18next.t('Index request failed with HTTP {{status}}', {
        status: response.status,
      })
    )
  }
  return parseMarketplaceIndex(await response.json())
}

export async function downloadMarketplaceVersion(
  indexUrl: string,
  plugin: MarketplacePlugin,
  entry: MarketplaceIndexVersion
) {
  const url = resolvePluginSourceUrl(indexUrl, entry.path)
  if (!url) {
    throw new Error(
      i18next.t(
        'This plugin path does not resolve within the source repository.'
      )
    )
  }
  const text = await fetchPluginSourceText(url, marketplaceFetch)
  const digest = await computeSourceSha256(text)
  const iconUrl =
    plugin.iconFile && resolvePluginSourceUrl(indexUrl, plugin.iconFile.path)
  const icon = iconUrl
    ? await fetchPluginIconDataUri(iconUrl, {
        sha256: plugin.iconFile?.sha256,
        fetchImpl: marketplaceFetch,
      })
    : null
  return { text, digest, icon }
}

export async function submitMarketplaceVersion(
  source: MarketplaceSource,
  plugin: MarketplacePlugin,
  entry: MarketplaceIndexVersion,
  file: Awaited<ReturnType<typeof downloadMarketplaceVersion>>,
  current?: TaskPluginListItem,
  refreshed?: MarketplaceIndex
) {
  const index = refreshed ?? (await fetchMarketplaceIndex(source.index_url))
  const freshPlugin = index.plugins.find((item) => item.key === plugin.key)
  const fresh =
    freshPlugin && findMarketplaceVersion(freshPlugin, entry.version)
  if (
    !fresh ||
    fresh.path !== entry.path ||
    fresh.sha256?.toLowerCase() !== entry.sha256?.toLowerCase() ||
    !isCompatibleVersion(fresh)
  ) {
    throw new Error(
      i18next.t('The version changed. Refresh and review it again.')
    )
  }
  if (
    findRevokedEntry(index, fresh.sha256 || file.digest || undefined) ||
    (!fresh.sha256 && !file.digest && index.revoked?.length)
  ) {
    throw new Error(i18next.t('Revoked or unverifiable release'))
  }
  if (
    fresh.sha256 &&
    file.digest &&
    file.digest !== fresh.sha256.toLowerCase()
  ) {
    throw new Error(i18next.t('SHA-256 mismatch'))
  }
  const detail = await installMarketplacePlugin({
    marketplaceIndexUrl: source.index_url,
    marketplaceKey: plugin.key,
    marketplaceVersion: entry.version,
    marketplaceCurrent: current && {
      source: current.source,
      version: current.meta.version,
      enabled: current.enabled,
      source_hash: current.source_hash,
    },
    source: file.text,
    sourceSha256: entry.sha256 || file.digest || undefined,
    remark: `${source.name} v${entry.version}`,
    icon: file.icon ?? undefined,
  })
  if (
    !detail.plugin?.active ||
    detail.meta.key !== plugin.key ||
    detail.meta.version !== entry.version
  ) {
    throw new Error(
      i18next.t('The requested version is not active. Refresh the plugin list.')
    )
  }
  return detail
}

export function invalidatePluginVersions(client: QueryClient, keys: string[]) {
  for (const name of [
    'task-plugins',
    'task-plugin-options',
    'request-plugin-options',
    'request-plugin-instances',
  ]) {
    void client.invalidateQueries({ queryKey: [name] })
  }
  for (const key of keys) {
    void client.invalidateQueries({ queryKey: ['task-plugin', key] })
    void client.invalidateQueries({ queryKey: ['task-plugin-versions', key] })
  }
}

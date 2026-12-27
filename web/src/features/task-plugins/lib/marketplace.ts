import gt from 'semver/functions/gt'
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
import valid from 'semver/functions/valid'

import type {
  MarketplaceRevokedEntry,
  MarketplacePluginAuthor,
  MarketplaceDocumentFile,
  MarketplaceDocument,
  MarketplaceIndex,
  MarketplaceIndexVersion,
  MarketplacePlugin,
  MarketplacePluginIcon,
  TaskPluginListItem,
} from '../types'
import { pluginProtocolClaimsSchema } from './plugin-meta-preview'
import { getPluginWebsite } from './plugin-website'

export const SUPPORTED_INDEX_VERSION = 1

const supportedKinds = new Set(['task', 'provider', 'transform', 'request'])
const hashPattern = /^[0-9a-f]{64}$/i

/**
 * Resolves a version's `path` against the index URL it was declared in, so the
 * same index works behind any raw prefix (GitHub raw, jsDelivr, a mirror).
 * Returns `null` when the path escapes to another origin or cannot be resolved.
 */
export function resolvePluginSourceUrl(
  indexUrl: string,
  path: string
): string | null {
  const trimmed = path.trim()
  if (!trimmed) return null
  let base: URL
  try {
    base = new URL(indexUrl)
  } catch {
    return null
  }
  let resolved: URL
  try {
    resolved = new URL(trimmed, base)
  } catch {
    return null
  }
  if (resolved.protocol !== 'http:' && resolved.protocol !== 'https:') {
    return null
  }
  // A relative path in an index must stay on the host that served the index;
  // an index that redirects source downloads elsewhere is not a source we can
  // reason about for integrity.
  if (
    resolved.username ||
    resolved.password ||
    base.username ||
    base.password ||
    resolved.origin !== base.origin
  ) {
    return null
  }
  return resolved.toString()
}

/**
 * Validates an untrusted index payload into the display shape. Unknown fields
 * are dropped and malformed plugin entries are skipped rather than failing the
 * whole source, because the index is only a display cache — admission still
 * happens server-side on the compiled source.
 */
export function parseMarketplaceIndex(payload: unknown): MarketplaceIndex {
  if (!payload || typeof payload !== 'object') {
    throw new Error('index is not an object')
  }
  const raw = payload as Record<string, unknown>
  const indexVersion = Number(raw.indexVersion)
  if (!Number.isFinite(indexVersion)) {
    throw new Error('index is missing indexVersion')
  }
  if (indexVersion !== SUPPORTED_INDEX_VERSION) {
    throw new Error(`unsupported indexVersion ${indexVersion}`)
  }
  const plugins: MarketplacePlugin[] = []
  const seen = new Set<string>()
  const duplicate = new Set<string>()
  if (Array.isArray(raw.plugins)) {
    for (const entry of raw.plugins) {
      const plugin = parseMarketplacePlugin(entry)
      if (!plugin) continue
      if (seen.has(plugin.key)) duplicate.add(plugin.key)
      seen.add(plugin.key)
      plugins.push(plugin)
    }
  }
  return {
    indexVersion,
    name: typeof raw.name === 'string' ? raw.name : '',
    revoked: parseRevokedEntries(raw.revoked),
    plugins: plugins
      .filter((plugin) => !duplicate.has(plugin.key))
      .sort((left, right) => {
        if (Boolean(left.recommended) !== Boolean(right.recommended)) {
          return left.recommended ? -1 : 1
        }
        const installs = (right.installs30d ?? 0) - (left.installs30d ?? 0)
        if (installs !== 0) return installs
        const difference = (right.sortPriority ?? 0) - (left.sortPriority ?? 0)
        if (difference !== 0) return difference
        if (left.key === right.key) return 0
        return left.key < right.key ? -1 : 1
      }),
  }
}

// 沿用 New API 市场索引 v1 的撤回记录和作者字段。
function parseRevokedEntries(value: unknown): MarketplaceRevokedEntry[] {
  if (!Array.isArray(value)) return []
  const entries: MarketplaceRevokedEntry[] = []
  for (const entry of value) {
    if (!entry || typeof entry !== 'object') continue
    const raw = entry as Record<string, unknown>
    const sha256 =
      typeof raw.sha256 === 'string' ? raw.sha256.trim().toLowerCase() : ''
    if (!/^[0-9a-f]{64}$/.test(sha256)) continue
    entries.push({
      sha256,
      key: typeof raw.key === 'string' ? raw.key : undefined,
      reason: parseMarketplaceDescription(raw.reason),
    })
  }
  return entries
}

function parseMarketplaceAuthor(
  value: unknown
): MarketplacePluginAuthor | undefined {
  if (!value || typeof value !== 'object') return undefined
  const raw = value as Record<string, unknown>
  const login = typeof raw.login === 'string' ? raw.login.trim() : ''
  if (!login || login.length > 64) return undefined
  return { login, url: getPluginWebsite(raw.url) }
}

function parseMarketplacePlugin(entry: unknown): MarketplacePlugin | null {
  if (!entry || typeof entry !== 'object') return null
  const raw = entry as Record<string, unknown>
  const key = typeof raw.key === 'string' ? raw.key.trim() : ''
  if (!key) return null

  const versions: MarketplaceIndexVersion[] = []
  const seen = new Set<string>()
  if (Array.isArray(raw.versions)) {
    for (const candidate of raw.versions) {
      if (!candidate || typeof candidate !== 'object') continue
      const rawVersion = candidate as Record<string, unknown>
      const version =
        typeof rawVersion.version === 'string' ? rawVersion.version.trim() : ''
      const path =
        typeof rawVersion.path === 'string' ? rawVersion.path.trim() : ''
      if (!version || !path) continue
      const kind =
        typeof rawVersion.kind === 'string' ? rawVersion.kind.trim() : ''
      if (kind && !supportedKinds.has(kind)) continue
      if (seen.has(version)) return null
      seen.add(version)
      versions.push({
        version,
        path,
        readme: parseMarketplaceDocument(rawVersion.readme),
        changelog: parseMarketplaceDocument(rawVersion.changelog),
        sha256:
          typeof rawVersion.sha256 === 'string'
            ? rawVersion.sha256.trim()
            : undefined,
        minApiVersion:
          rawVersion.minApiVersion == null
            ? undefined
            : Number(rawVersion.minApiVersion),
        kind: kind || undefined,
        allowedHosts: stringArray(rawVersion.allowedHosts),
        baseUrl:
          typeof rawVersion.baseUrl === 'string' && rawVersion.baseUrl.trim()
            ? rawVersion.baseUrl.trim()
            : undefined,
        auth: typeof rawVersion.auth === 'string' ? rawVersion.auth : undefined,
      })
    }
  }
  if (versions.length === 0) return null

  const declaredLatest = typeof raw.latest === 'string' ? raw.latest.trim() : ''
  const latest = versions.some((entry) => entry.version === declaredLatest)
    ? declaredLatest
    : versions[0].version

  // `icon` is a LobeHub name or the text scheme, exactly what meta.icon admits.
  // Inline data URIs and remote URLs are dropped: image logos ship as sidecar
  // files declared in `iconFile`, and are only ever loaded from the index's own
  // origin, so an index cannot turn the marketplace page into a beacon.
  let icon: string | undefined
  if (typeof raw.icon === 'string') {
    const trimmed = raw.icon.trim()
    if (
      trimmed &&
      trimmed.length <= 128 &&
      !trimmed.startsWith('data:') &&
      !trimmed.includes('://')
    ) {
      icon = trimmed
    }
  }
  let iconFile: MarketplacePluginIcon | undefined
  if (raw.iconFile && typeof raw.iconFile === 'object') {
    const rawIconFile = raw.iconFile as Record<string, unknown>
    const iconPath =
      typeof rawIconFile.path === 'string' ? rawIconFile.path.trim() : ''
    if (/\.(svg|png)$/i.test(iconPath)) {
      iconFile = {
        path: iconPath,
        sha256:
          typeof rawIconFile.sha256 === 'string'
            ? rawIconFile.sha256.trim()
            : undefined,
      }
    }
  }

  return {
    key,
    latestUnconfirmed: latest !== declaredLatest,
    task: typeof raw.task === 'boolean' ? raw.task : undefined,
    provider: typeof raw.provider === 'boolean' ? raw.provider : undefined,
    transform: typeof raw.transform === 'boolean' ? raw.transform : undefined,
    author: parseMarketplaceAuthor(raw.author),
    repo: getPluginWebsite(raw.repo),
    code:
      typeof raw.code === 'string' && raw.code.trim()
        ? raw.code.trim()
        : undefined,
    installs30d:
      typeof raw.installs30d === 'number' &&
      Number.isSafeInteger(raw.installs30d) &&
      raw.installs30d >= 0
        ? raw.installs30d
        : undefined,
    recommended: raw.recommended === true,
    sortPriority:
      typeof raw.sortPriority === 'number' &&
      Number.isInteger(raw.sortPriority) &&
      raw.sortPriority >= -2147483648 &&
      raw.sortPriority <= 2147483647
        ? raw.sortPriority
        : 0,
    website: getPluginWebsite(raw.website),
    name: typeof raw.name === 'string' && raw.name ? raw.name : key,
    icon,
    iconFile,
    description: parseMarketplaceDescription(raw.description),
    channelTypes: numberArray(raw.channelTypes),
    models: stringArray(raw.models),
    protocols: pluginProtocolClaimsSchema.safeParse(raw.protocols).data,
    latest,
    versions,
  }
}

function parseMarketplaceDescription(
  value: unknown
): string | Record<string, string> | undefined {
  if (typeof value === 'string') return value
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return undefined
  }
  const mapped: Record<string, string> = {}
  for (const [locale, text] of Object.entries(
    value as Record<string, unknown>
  )) {
    if (typeof text === 'string') mapped[locale] = text
  }
  return Object.keys(mapped).length > 0 ? mapped : undefined
}

function isCanonicalLanguageTag(tag: string): boolean {
  try {
    return Intl.getCanonicalLocales(tag)[0] === tag
  } catch {
    return false
  }
}

function parseMarketplaceDocumentFile(
  value: unknown
): MarketplaceDocumentFile | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return undefined
  }
  const raw = value as Record<string, unknown>
  const path = typeof raw.path === 'string' ? raw.path.trim() : ''
  if (!path) return undefined
  let sha256: string | undefined
  if (raw.sha256 != null) {
    if (typeof raw.sha256 !== 'string' || !/^[0-9a-f]{64}$/i.test(raw.sha256)) {
      return undefined
    }
    sha256 = raw.sha256.toLowerCase()
  }

  let sourceUrl: string | undefined
  if (typeof raw.sourceUrl === 'string') {
    const page = raw.sourceUrl.trim()
    const http = /^http:\/\//i.test(page)
    if (getPluginWebsite(http ? `https://${page.slice(7)}` : page)) {
      sourceUrl = page
    }
  }
  return { path, sha256, sourceUrl }
}

function parseMarketplaceDocument(
  value: unknown
): MarketplaceDocument | undefined {
  const file = parseMarketplaceDocumentFile(value)
  if (!file) return undefined
  const rawTranslations = (value as Record<string, unknown>).translations
  if (
    !rawTranslations ||
    typeof rawTranslations !== 'object' ||
    Array.isArray(rawTranslations)
  ) {
    return file
  }
  const translations: Record<string, MarketplaceDocumentFile> = {}
  let count = 0
  for (const [tag, entry] of Object.entries(rawTranslations)) {
    if (count === 10) break
    const translation = parseMarketplaceDocumentFile(entry)
    if (tag === 'en' || !isCanonicalLanguageTag(tag) || !translation) continue
    translations[tag] = translation
    count++
  }
  return count ? { ...file, translations } : file
}

function stringArray(value: unknown): string[] | undefined {
  if (!Array.isArray(value)) return undefined
  if (!value.every((item) => typeof item === 'string' && item.length > 0)) {
    return undefined
  }
  return value
}

function numberArray(value: unknown): number[] | undefined {
  if (!Array.isArray(value)) return undefined
  const items = value.filter(
    (item): item is number => typeof item === 'number' && Number.isFinite(item)
  )
  return items.length > 0 ? items : undefined
}

export function findMarketplaceVersion(
  plugin: MarketplacePlugin,
  version: string
): MarketplaceIndexVersion | undefined {
  return plugin.versions.find((entry) => entry.version === version)
}

export type InstallState =
  | { status: 'not_installed' }
  | { status: 'up_to_date'; installedVersion: string }
  | { status: 'upgradable'; installedVersion: string; latestVersion: string }
  | { status: 'modified' | 'newer'; installedVersion: string }
  | { status: 'diverged'; installedVersion: string; latestVersion: string }

/**
 * Compares a marketplace entry against the gateway's installed plugins.
 *
 * `diverged` covers the case where a plugin is installed at a version the index
 * does not list (locally uploaded, or the source rolled a version back): the UI
 * must not call that an upgrade, because installing would move the gateway to a
 * version it may already have moved away from deliberately.
 */
export function deriveInstallState(
  plugin: MarketplacePlugin,
  installed: TaskPluginListItem[]
): InstallState {
  const match = installed.find((item) => item.meta.key === plugin.key)
  if (!match) return { status: 'not_installed' }

  const installedVersion = match.meta.version
  const current = findMarketplaceVersion(plugin, installedVersion)
  if (
    current?.sha256 &&
    hashPattern.test(current.sha256) &&
    current.sha256.toLowerCase() !== match.source_hash?.toLowerCase()
  ) {
    return { status: 'modified', installedVersion }
  }
  if (installedVersion === plugin.latest) {
    return { status: 'up_to_date', installedVersion }
  }
  if (!current) {
    return {
      status: 'diverged',
      installedVersion,
      latestVersion: plugin.latest,
    }
  }
  if (!isNewerRelease(plugin, installedVersion)) {
    return { status: 'newer', installedVersion }
  }
  return {
    status: 'upgradable',
    installedVersion,
    latestVersion: plugin.latest,
  }
}

/**
 * Built-in version shown next to the marketplace latest. Factory-served items
 * do not carry `factory_meta` (their `meta` *is* the factory meta); overridden
 * factory plugins expose the shadowed built-in on `factory_meta`.
 */
export function marketplaceBuiltInVersion(
  installed?: TaskPluginListItem
): string | undefined {
  if (!installed) return undefined
  if (installed.source === 'factory') return installed.meta.version
  return installed.factory_meta?.version
}

export function isStaleFactoryOverride(item: TaskPluginListItem): boolean {
  return (
    item.source === 'override_over_factory' &&
    item.factory_meta != null &&
    item.factory_meta.version !== item.meta.version
  )
}

/**
 * A source is only integrity-checked when every listed version carries a
 * sha256. Anything less and installs from it cannot be pinned, so the UI warns.
 */
export function indexHasIntegrityHashes(index: MarketplaceIndex): boolean {
  return (
    index.plugins.length > 0 &&
    index.plugins.every((plugin) =>
      plugin.versions.every((version) => hashPattern.test(version.sha256 ?? ''))
    )
  )
}

export const DEFAULT_MARKETPLACE_INDEX_URL =
  'https://www.nexustok.ai/api/v1/plugins/index.json'

export const GITHUB_MARKETPLACE_INDEX_URL =
  'https://raw.githubusercontent.com/c1cadaBob/NexusTok-plugins/main/index.json'

/**
 * Both built-in indexes are maintained by the project. Other configured
 * sources get an explicit at-your-own-risk label.
 */
export function isDefaultMarketplaceSource(indexUrl: string): boolean {
  const normalized = indexUrl.trim()
  return (
    normalized === DEFAULT_MARKETPLACE_INDEX_URL ||
    normalized === GITHUB_MARKETPLACE_INDEX_URL
  )
}

export function findRevokedEntry(
  index: MarketplaceIndex | undefined,
  sourceHash: string | undefined
): MarketplaceRevokedEntry | undefined {
  const hash = sourceHash?.trim().toLowerCase()
  if (!hash) return undefined
  return index?.revoked?.find((entry) => entry.sha256 === hash)
}

export type MarketplaceUpdate = {
  plugin: MarketplacePlugin
  installed: TaskPluginListItem
  target: MarketplaceIndexVersion
  skip?:
    | 'disabled'
    | 'revoked'
    | 'unverified'
    | 'modified'
    | 'version'
    | 'incompatible'
    | 'unavailable'
    | 'restricted'
}

// 只将来源明确指定且版本严格递增的发布版纳入批量操作。
function isNewerRelease(plugin: MarketplacePlugin, current: string) {
  return (
    !plugin.latestUnconfirmed &&
    valid(plugin.latest) &&
    valid(current) &&
    gt(plugin.latest, current)
  )
}

export function isCompatibleVersion(entry: MarketplaceIndexVersion) {
  return entry.minApiVersion == null || entry.minApiVersion === 1
}

export function marketplaceKinds(plugin: MarketplacePlugin) {
  const kind = findMarketplaceVersion(plugin, plugin.latest)?.kind
  const kinds: string[] = []
  if (plugin.provider || kind === 'provider') kinds.push('provider')
  if (plugin.transform || kind === 'request' || kind === 'transform') {
    kinds.push('request')
  }
  if (plugin.task || !kinds.length) kinds.push('task')
  return kinds
}

export function isRestrictedMarketplaceKey(
  indexUrl: string,
  key: string,
  installed?: TaskPluginListItem
) {
  return (
    !isDefaultMarketplaceSource(indexUrl) &&
    (Boolean(installed && installed.source !== 'override') ||
      !/^[^_]+_.+/.test(key))
  )
}

export function getMarketplaceUpdates(
  index: MarketplaceIndex,
  installed: TaskPluginListItem[],
  indexUrl?: string
): MarketplaceUpdate[] {
  const updates: MarketplaceUpdate[] = []
  const byKey = new Map(installed.map((item) => [item.meta.key, item]))
  for (const plugin of index.plugins) {
    const local = byKey.get(plugin.key)
    if (!local || local.meta.version === plugin.latest) continue
    byKey.delete(plugin.key)
    const current = findMarketplaceVersion(plugin, local.meta.version)
    const target = findMarketplaceVersion(plugin, plugin.latest)
    if (!target) continue

    let skip: MarketplaceUpdate['skip']
    if (
      findRevokedEntry(index, local.source_hash) ||
      findRevokedEntry(index, target.sha256)
    ) {
      skip = 'revoked'
    } else if (!local.enabled) {
      skip = 'disabled'
    } else if (!local.active || local.runtime_status !== 'registered') {
      skip = 'unavailable'
    } else if (
      indexUrl &&
      isRestrictedMarketplaceKey(indexUrl, plugin.key, local)
    ) {
      skip = 'restricted'
    } else if (!current || !isNewerRelease(plugin, local.meta.version)) {
      skip = 'version'
    } else if (!isCompatibleVersion(target)) {
      skip = 'incompatible'
    } else if (
      ![current.sha256, target.sha256, local.source_hash].every(
        (hash) => hash && hashPattern.test(hash)
      )
    ) {
      skip = 'unverified'
    } else if (
      local.source_hash.toLowerCase() !== current.sha256?.toLowerCase()
    ) {
      skip = 'modified'
    }
    updates.push({ plugin, installed: local, target, skip })
  }
  return updates
}

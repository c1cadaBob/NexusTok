import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { resolveLocalizedText } from '@/lib/localized-text'

import { resolvePluginSourceUrl } from '../lib/marketplace'
import { marketplaceFetch } from '../lib/marketplace-install'
import { computeSourceSha256, fetchPluginSourceText } from '../lib/plugin-url'
import type { MarketplaceDocument as DocumentEntry } from '../types'

export function MarketplaceDocument({
  indexUrl,
  entry,
}: {
  indexUrl: string
  entry: DocumentEntry
}) {
  const { t, i18n } = useTranslation()
  const languages = Object.fromEntries(
    Object.keys(entry.translations ?? {}).map((tag) => [tag, tag])
  )
  const tag = resolveLocalizedText({ ...languages, en: 'en' }, i18n.language)
  const file = entry.translations?.[tag] ?? entry
  const url = resolvePluginSourceUrl(indexUrl, file.path)
  const query = useQuery({
    queryKey: [
      'task-plugin-marketplace-document',
      indexUrl,
      file.path,
      file.sha256,
    ],
    retry: false,
    meta: { errorToast: false },
    queryFn: async () => {
      if (!url) {
        throw new Error(
          t('This plugin path does not resolve within the source repository.')
        )
      }
      const text = await fetchPluginSourceText(url, marketplaceFetch)
      if (file.sha256 && (await computeSourceSha256(text)) !== file.sha256) {
        throw new Error(t('Document integrity could not be verified.'))
      }
      return text
    },
  })
  if (query.isPending) return <LoadingState />
  if (query.isError) {
    return (
      <ErrorState
        description={query.error.message}
        onRetry={() => void query.refetch()}
      />
    )
  }
  // 只展示文字，文档里的远程图片和脚本不会随预览加载。
  return (
    <pre className='bg-muted/30 max-h-[35vh] overflow-auto rounded-lg border p-3 text-sm wrap-anywhere whitespace-pre-wrap'>
      {query.data}
    </pre>
  )
}

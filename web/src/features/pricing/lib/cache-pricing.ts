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
import {
  BILLING_PRICING_VARS,
  type BillingVar,
  type ParsedTaskTier,
  type ParsedTier,
} from './billing-expr'

export type CachePricingMode = 'generic' | 'standard' | 'claude'

export const CACHE_PRICING_MODES: Record<
  CachePricingMode,
  {
    label: string
    hints: readonly string[]
    variables: readonly string[]
  }
> = {
  generic: {
    label: 'Generic / Gemini',
    hints: ['Cache reads'],
    variables: ['cr'],
  },
  standard: {
    label: 'Standard',
    hints: ['Cache Read', 'Cache Write'],
    variables: ['cr', 'cc'],
  },
  claude: {
    label: 'Claude',
    hints: ['5 minutes / 1 hour'],
    variables: ['cr', 'cc', 'cc1h'],
  },
}

// 现有表达式仅区分通用写入和 Claude 分时写入。提示缓存的保留时长不等于计费类别。
export function getCachePricingMode(
  variables: Iterable<string>,
  modelName?: string
): CachePricingMode {
  const used = new Set(variables)
  if (used.has('cc1h') || modelName?.toLowerCase().includes('claude')) {
    return 'claude'
  }
  return used.has('cc') ? 'standard' : 'generic'
}

export function getTierCachePricingMode(
  tiers: readonly (ParsedTier | ParsedTaskTier)[],
  modelName?: string
): CachePricingMode {
  const keys = BILLING_PRICING_VARS.filter(
    ({ field, group }) =>
      group === 'cache' &&
      field &&
      tiers.some(
        (tier) => !('unitPrices' in tier) && typeof tier[field] === 'number'
      )
  ).map((v) => v.key)
  return getCachePricingMode(keys, modelName)
}

export function getCachePriceLabels(
  variable: Pick<BillingVar, 'key' | 'label'> &
    Partial<Pick<BillingVar, 'shortLabel'>>,
  mode: CachePricingMode
) {
  if (variable.key === 'cc') {
    return mode === 'claude'
      ? { label: 'Cache create (5m) price', shortLabel: 'Cache Write (5m)' }
      : { label: 'Standard cache write price', shortLabel: 'Cache Write' }
  }
  return {
    label: variable.label,
    shortLabel: variable.shortLabel ?? variable.label,
  }
}

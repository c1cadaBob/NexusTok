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
import type { StatusBadgeProps } from '@/components/status-badge'
import {
  formatCurrencyFromUSD,
  formatQuotaWithCurrency,
  getCurrencyDisplay,
} from '@/lib/currency'
import { formatNumber, formatTimestampToDate } from '@/lib/format'

import type { TopupRecord, TopupStatus } from '../types'

// ============================================================================
// Billing Utility Functions
// ============================================================================

interface StatusConfig {
  variant: StatusBadgeProps['variant']
  label: string
}

/**
 * Status badge configuration
 */
export const STATUS_CONFIG: Record<TopupStatus, StatusConfig> = {
  success: {
    variant: 'success',
    label: 'Success',
  },
  pending: {
    variant: 'warning',
    label: 'Pending',
  },
  failed: {
    variant: 'danger',
    label: 'Failed',
  },
  expired: {
    variant: 'danger',
    label: 'Expired',
  },
}

/**
 * Get status badge configuration
 */
export function getStatusConfig(status: TopupStatus): StatusConfig {
  return STATUS_CONFIG[status] || STATUS_CONFIG.pending
}

/**
 * Payment method display names
 */
export const PAYMENT_METHOD_NAMES: Record<string, string> = {
  stripe: 'Stripe',
  alipay: 'Alipay',
  wxpay: 'WeChat Pay',
  waffo: 'Waffo',
  waffo_pancake: 'Waffo Pancake',
  creem: 'Creem',
}

/**
 * Get payment method display name
 */
export function getPaymentMethodName(
  method: string,
  t?: (key: string) => string
): string {
  const name = PAYMENT_METHOD_NAMES[method] || method
  return t ? t(name) : name
}

/**
 * Format timestamp to readable date string
 */
export function formatTimestamp(timestamp: number): string {
  return formatTimestampToDate(timestamp)
}

// 购买量和网关结账金额分开显示。订阅的关联记录没有钱包到账额度。
export function formatBillingAmounts(record: TopupRecord): {
  credited: string
  payment: string
} {
  const provider =
    record.payment_provider ||
    (record.trade_no.startsWith('ref_') ? record.payment_method : '')
  const payment = [
    formatNumber(record.checkout_money ?? record.money),
    record.checkout_currency,
  ]
    .filter(Boolean)
    .join(' ')
  const quota =
    record.credit_quota ?? (provider === 'creem' ? record.amount : undefined)
  if (quota != null && getCurrencyDisplay().meta.kind === 'tokens') {
    return { credited: formatNumber(quota), payment }
  }
  const options = { digitsLarge: 2, digitsSmall: 6, abbreviate: false }
  if (provider === 'creem') {
    return { credited: formatQuotaWithCurrency(quota, options), payment }
  }
  let units = record.fractional_units ?? record.amount
  if (provider === 'stripe' && (record.checkout_money != null || units > 0)) {
    units = record.money
  }
  return { credited: formatCurrencyFromUSD(units, options), payment }
}

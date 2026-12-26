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
import { describe, expect, test } from 'vitest'

import { formatCurrencyFromUSD } from '@/lib/currency'
import { formatNumber } from '@/lib/format'
import {
  useSystemConfigStore,
  DEFAULT_CURRENCY_CONFIG,
} from '@/stores/system-config-store'

import { PAYMENT_TYPES } from '../constants'
import type { TopupRecord } from '../types'
import { formatBillingAmounts, getStatusConfig } from './billing'
import {
  dispatchSelectedPayment,
  isStripePayment,
  isWaffoPayment,
  isWaffoPancakePayment,
} from './payment'

describe('payment type classification', () => {
  test('keeps Waffo and Waffo Pancake on their dedicated flows', () => {
    expect(isWaffoPayment(PAYMENT_TYPES.WAFFO)).toBe(true)
    expect(isWaffoPayment(PAYMENT_TYPES.WAFFO_PANCAKE)).toBe(false)
    expect(isWaffoPancakePayment(PAYMENT_TYPES.WAFFO_PANCAKE)).toBe(true)
    expect(isWaffoPancakePayment(PAYMENT_TYPES.WAFFO)).toBe(false)
    expect(isStripePayment(PAYMENT_TYPES.STRIPE)).toBe(true)
  })
})

describe('payment dispatch', () => {
  test('keeps the selected Waffo method index through confirmation', async () => {
    const calls: string[] = []
    const success = await dispatchSelectedPayment(
      { name: 'Waffo Card', type: PAYMENT_TYPES.WAFFO },
      120,
      3,
      {
        regular: async () => {
          calls.push('regular')
          return false
        },
        waffo: async (amount, index) => {
          calls.push(`waffo:${amount}:${index}`)
          return true
        },
        waffoPancake: async () => {
          calls.push('pancake')
          return false
        },
      }
    )

    expect(success).toBe(true)
    expect(calls).toEqual(['waffo:120:3'])
  })

  test('does not create a Waffo order without a selected method index', async () => {
    let called = false
    const success = await dispatchSelectedPayment(
      { name: 'Waffo Card', type: PAYMENT_TYPES.WAFFO },
      120,
      null,
      {
        regular: async () => false,
        waffo: async () => {
          called = true
          return true
        },
        waffoPancake: async () => false,
      }
    )

    expect(success).toBe(false)
    expect(called).toBe(false)
  })
})

test('历史记录区分购买量、精确到账与网关小计，失败订单不显示为待支付', () => {
  const { config, setConfig } = useSystemConfigStore.getState()
  const order: TopupRecord = {
    id: 1,
    user_id: 1,
    trade_no: 'stripe_order',
    payment_method: 'stripe',
    payment_provider: 'stripe',
    amount: 0,
    fractional_units: 1.5,
    money: 2.25,
    checkout_money: 1.8,
    checkout_currency: 'USD',
    credit_quota: 1125000,
    create_time: 1,
    status: 'success',
  }
  try {
    setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
    expect(formatBillingAmounts(order)).toEqual({
      credited: formatCurrencyFromUSD(2.25),
      payment: `${formatNumber(1.8)} USD`,
    })
    expect(
      formatBillingAmounts({ ...order, payment_provider: 'waffo' }).credited
    ).toBe(formatCurrencyFromUSD(1.5))
    const legacy = {
      ...order,
      trade_no: 'ref_legacy',
      payment_provider: '',
      payment_method: 'creem',
      amount: 500000,
      credit_quota: undefined,
      checkout_money: undefined,
      checkout_currency: undefined,
      fractional_units: undefined,
      money: 9.99,
    }
    expect(formatBillingAmounts(legacy)).toEqual({
      credited: formatCurrencyFromUSD(1),
      payment: formatNumber(9.99),
    })
    expect(
      formatBillingAmounts({
        ...legacy,
        trade_no: 'sub_ref_plan',
        amount: 0,
        payment_provider: 'stripe',
      }).credited
    ).toBe(formatCurrencyFromUSD(0))
    setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'TOKENS',
        quotaPerUnit: 1000,
      },
    })
    expect(formatBillingAmounts(order).credited).toBe(formatNumber(1125000))
    expect(formatBillingAmounts(legacy).credited).toBe(formatNumber(500000))
    expect(getStatusConfig('failed').label).toBe('Failed')
  } finally {
    setConfig(config)
  }
})

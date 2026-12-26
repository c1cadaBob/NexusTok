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
  PAYMENT_TYPES,
  DEFAULT_PRESET_MULTIPLIERS,
  DEFAULT_PAYMENT_TYPE,
  DEFAULT_MIN_TOPUP,
} from '../constants'
import type { PaymentMethod, PresetAmount, TopupInfo } from '../types'

// ============================================================================
// Payment Processing Functions
// ============================================================================

/**
 * Check if browser is Safari
 */
function isSafariBrowser(): boolean {
  return (
    navigator.userAgent.includes('Safari') &&
    !navigator.userAgent.includes('Chrome')
  )
}

/**
 * Submit payment form (for non-Stripe payments)
 */
export function submitPaymentForm(
  url: string,
  params: Record<string, unknown>
): void {
  const form = document.createElement('form')
  form.action = url
  form.method = 'POST'

  // Don't open in new tab for Safari
  if (!isSafariBrowser()) {
    form.target = '_blank'
  }

  // Add form parameters
  Object.entries(params).forEach(([key, value]) => {
    const input = document.createElement('input')
    input.type = 'hidden'
    input.name = key
    input.value = String(value)
    form.appendChild(input)
  })

  document.body.appendChild(form)
  form.submit()
  document.body.removeChild(form)
}

/**
 * Check if payment method is Stripe
 */
export function isStripePayment(paymentType: string): boolean {
  return paymentType === PAYMENT_TYPES.STRIPE
}

/**
 * Check if payment method is Waffo
 */
export function isWaffoPayment(paymentType: string): boolean {
  return paymentType === PAYMENT_TYPES.WAFFO
}

/**
 * Check if payment method is Waffo Pancake
 *
 * Pancake is a metered-style payment that goes through a dedicated checkout
 * URL flow rather than the generic epay form submission, so it must be
 * special-cased in payment dispatch logic.
 */
export function isWaffoPancakePayment(paymentType: string): boolean {
  return paymentType === PAYMENT_TYPES.WAFFO_PANCAKE
}

export interface PaymentProcessors {
  regular: (topupAmount: number, paymentType: string) => Promise<boolean>
  waffo: (topupAmount: number, payMethodIndex: number) => Promise<boolean>
  waffoPancake: (topupAmount: number) => Promise<boolean>
}

export async function dispatchSelectedPayment(
  paymentMethod: PaymentMethod,
  topupAmount: number,
  waffoMethodIndex: number | null,
  processors: PaymentProcessors
): Promise<boolean> {
  if (isWaffoPayment(paymentMethod.type)) {
    if (waffoMethodIndex === null) {
      return false
    }
    return processors.waffo(topupAmount, waffoMethodIndex)
  }

  if (isWaffoPancakePayment(paymentMethod.type)) {
    return processors.waffoPancake(topupAmount)
  }

  return processors.regular(topupAmount, paymentMethod.type)
}

/** 单个方式的下限只影响自身，不能降低网关要求。 */
export function getPaymentMinimum(
  info: TopupInfo | null,
  method: Pick<PaymentMethod, 'type' | 'min_topup'>
): number {
  let minimum = info?.min_topup ?? DEFAULT_MIN_TOPUP
  if (isStripePayment(method.type)) {
    minimum = info?.stripe_min_topup ?? DEFAULT_MIN_TOPUP
  } else if (isWaffoPancakePayment(method.type)) {
    minimum = info?.waffo_pancake_min_topup ?? DEFAULT_MIN_TOPUP
  } else if (isWaffoPayment(method.type)) {
    minimum = info?.waffo_min_topup ?? DEFAULT_MIN_TOPUP
  }
  return Math.max(1, minimum, method.min_topup ?? 0)
}

// Waffo 按钮和普通支付方式分开配置。
function paymentMethods(
  info: TopupInfo | null
): Pick<PaymentMethod, 'type' | 'min_topup'>[] {
  const methods = info?.pay_methods ?? []
  if (info?.enable_waffo_topup && info.waffo_pay_methods?.length) {
    return [...methods, { type: PAYMENT_TYPES.WAFFO }]
  }
  if (methods.length) return methods
  if (info?.enable_stripe_topup) return [{ type: PAYMENT_TYPES.STRIPE }]
  if (info?.enable_waffo_topup) return [{ type: PAYMENT_TYPES.WAFFO }]
  if (info?.enable_waffo_pancake_topup) {
    return [{ type: PAYMENT_TYPES.WAFFO_PANCAKE }]
  }
  return [{ type: DEFAULT_PAYMENT_TYPE }]
}

export function getMinTopupAmount(info: TopupInfo | null): number {
  return getPaymentMinimum(info, paymentMethods(info)[0])
}

export function getLowestTopupAmount(info: TopupInfo | null): number {
  return Math.min(
    ...paymentMethods(info).map((method) => getPaymentMinimum(info, method))
  )
}

export function getDefaultPaymentType(
  info: TopupInfo | null,
  amount?: number
): string | undefined {
  if (
    info &&
    !info.enable_online_topup &&
    !info.enable_stripe_topup &&
    !info.enable_waffo_pancake_topup &&
    !info.enable_waffo_topup
  ) {
    return undefined
  }
  return paymentMethods(info).find(
    (method) =>
      amount === undefined || amount >= getPaymentMinimum(info, method)
  )?.type
}

/**
 * Generate preset amounts based on minimum topup
 */
export function generatePresetAmounts(minAmount: number): PresetAmount[] {
  return DEFAULT_PRESET_MULTIPLIERS.map((multiplier) => ({
    value: minAmount * multiplier,
  }))
}

/**
 * Merge custom preset amounts with discounts
 */
export function mergePresetAmounts(
  amountOptions: number[],
  discounts: Record<number, number>
): PresetAmount[] {
  if (!amountOptions || amountOptions.length === 0) {
    return []
  }

  return amountOptions.map((amount) => ({
    value: amount,
    discount: discounts[amount] || 1.0,
  }))
}

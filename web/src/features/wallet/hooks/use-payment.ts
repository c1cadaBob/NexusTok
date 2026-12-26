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
import i18next from 'i18next'
import { useState, useCallback, useRef } from 'react'
import { toast } from 'sonner'

import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'

import {
  calculateAmount,
  calculateStripeAmount,
  calculateWaffoAmount,
  calculateWaffoPancakeAmount,
  requestPayment,
  requestStripePayment,
  isApiSuccess,
} from '../api'
import {
  isStripePayment,
  isWaffoPayment,
  isWaffoPancakePayment,
  submitPaymentForm,
} from '../lib'
import type { AmountRequest, AmountResponse } from '../types'

// ============================================================================
// Payment Hook
// ============================================================================

type AmountCalculator = (request: AmountRequest) => Promise<AmountResponse>

export interface PaymentAmountCalculators {
  regular: AmountCalculator
  stripe: AmountCalculator
  waffo: AmountCalculator
  waffoPancake: AmountCalculator
}

const defaultPaymentAmountCalculators: PaymentAmountCalculators = {
  regular: calculateAmount,
  stripe: calculateStripeAmount,
  waffo: calculateWaffoAmount,
  waffoPancake: calculateWaffoPancakeAmount,
}

interface PaymentQuote {
  amount: number
  creditQuota?: number
  currency?: string
}

export async function requestPaymentAmount(
  topupAmount: number,
  paymentType: string,
  calculators: PaymentAmountCalculators = defaultPaymentAmountCalculators
): Promise<PaymentQuote> {
  let calculator = calculators.regular
  if (isStripePayment(paymentType)) {
    calculator = calculators.stripe
  } else if (isWaffoPayment(paymentType)) {
    calculator = calculators.waffo
  } else if (isWaffoPancakePayment(paymentType)) {
    calculator = calculators.waffoPancake
  }

  const response = await calculator({ amount: topupAmount })
  if (!isApiSuccess(response)) {
    throw createServerError(
      response.data || response,
      i18next.t('Payment request failed')
    )
  }
  const amount = Number(response.data)
  if (!Number.isFinite(amount) || amount <= 0) {
    throw new Error(i18next.t('Payment request failed'))
  }
  return {
    amount,
    creditQuota: response.credit_quota,
    currency: response.checkout_currency,
  }
}

export function usePayment() {
  const [quote, setQuote] = useState<PaymentQuote>({ amount: 0 })
  const [calculating, setCalculating] = useState(false)
  const [processing, setProcessing] = useState(false)

  // 切换方式、数量或清空输入后，旧报价与旧错误都不再生效。
  const latestQuote = useRef(0)
  const calculatePaymentAmount = useCallback(
    async (
      topupAmount: number,
      paymentType: string | undefined,
      confirm = false
    ) => {
      const id = ++latestQuote.current
      if (
        !paymentType ||
        !Number.isSafeInteger(topupAmount) ||
        topupAmount <= 0
      ) {
        setQuote({ amount: 0 })
        setCalculating(false)
        return 0
      }
      setCalculating(true)
      try {
        const next = await requestPaymentAmount(topupAmount, paymentType)
        if (id !== latestQuote.current) return 0
        setQuote(next)
        return next.amount
      } catch (error) {
        if (id === latestQuote.current) {
          setQuote({ amount: 0 })
          if (confirm) {
            handleServerError(error, i18next.t('Payment request failed'))
          }
        }
        return 0
      } finally {
        if (id === latestQuote.current) setCalculating(false)
      }
    },
    []
  )

  // Process payment
  const processPayment = useCallback(
    async (topupAmount: number, paymentType: string) => {
      try {
        setProcessing(true)

        const isStripe = isStripePayment(paymentType)
        const amount = Math.floor(topupAmount)

        const response = isStripe
          ? await requestStripePayment({
              amount,
              payment_method: 'stripe',
            })
          : await requestPayment({
              amount,
              payment_method: paymentType,
            })

        if (!isApiSuccess(response)) {
          handleServerError(response, i18next.t('Payment request failed'))
          return false
        }

        // Handle Stripe payment
        if (isStripe && response.data?.pay_link) {
          window.open(response.data.pay_link as string, '_blank')
          toast.success(i18next.t('Redirecting to payment page...'))
          return true
        }

        // Handle non-Stripe payment
        if (!isStripe && response.data) {
          const url = (response as unknown as { url?: string }).url
          if (url) {
            submitPaymentForm(url, response.data)
            toast.success(i18next.t('Redirecting to payment page...'))
            return true
          }
        }

        return false
      } catch (error) {
        handleServerError(error, i18next.t('Payment request failed'))
        return false
      } finally {
        setProcessing(false)
      }
    },
    []
  )

  return {
    ...quote,
    calculating,
    processing,
    calculatePaymentAmount,
    processPayment,
  }
}

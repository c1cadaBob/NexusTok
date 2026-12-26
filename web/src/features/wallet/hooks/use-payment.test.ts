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
import { act, renderHook } from '@testing-library/react'
import { describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { PAYMENT_TYPES } from '../constants'
import { requestPaymentAmount, usePayment } from './use-payment'

describe('payment amount routing', () => {
  test('uses the dedicated Waffo amount calculator', async () => {
    const calls: string[] = []
    const amount = await requestPaymentAmount(120, PAYMENT_TYPES.WAFFO, {
      regular: async () => {
        calls.push('regular')
        return { success: true, data: '1' }
      },
      stripe: async () => {
        calls.push('stripe')
        return { success: true, data: '2' }
      },
      waffo: async (request) => {
        calls.push(`waffo:${request.amount}`)
        return {
          success: true,
          data: '18.75',
          credit_quota: 120,
          checkout_currency: 'USD',
        }
      },
      waffoPancake: async () => {
        calls.push('pancake')
        return { success: true, data: '4' }
      },
    })

    expect(amount).toEqual({ amount: 18.75, creditQuota: 120, currency: 'USD' })
    expect(calls).toEqual(['waffo:120'])
  })
})

test.each(['success', 'failure'])(
  '新网关报价生效后忽略旧请求的 %s',
  async (outcome) => {
    let release!: () => void
    const pending = new Promise<void>((resolve) => {
      release = resolve
    })
    vi.spyOn(api, 'post')
      .mockImplementationOnce(async () => {
        await pending
        if (outcome === 'failure') throw new Error('旧请求失败')
        return { data: { success: true, data: '12.00' } }
      })
      .mockResolvedValueOnce({ data: { success: true, data: '1.50' } })
    const { result } = renderHook(usePayment)
    let first!: Promise<number>
    await act(async () => {
      first = result.current.calculatePaymentAmount(
        2500000,
        PAYMENT_TYPES.ALIPAY
      )
      await result.current.calculatePaymentAmount(
        750000,
        PAYMENT_TYPES.WAFFO_PANCAKE
      )
    })
    expect(result.current.amount).toBe(1.5)
    await act(async () => {
      release()
      expect(await first).toBe(0)
    })
    expect(result.current.amount).toBe(1.5)
    expect(result.current.calculating).toBe(false)
  }
)

test('低于所有网关下限时清空预览并停止询价', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValueOnce({
    data: { success: true, data: '1.50' },
  })
  const { result } = renderHook(usePayment)
  await act(async () => {
    await result.current.calculatePaymentAmount(750000, PAYMENT_TYPES.ALIPAY)
  })
  expect(result.current.amount).toBe(1.5)
  await act(async () => {
    await result.current.calculatePaymentAmount(1, undefined)
  })
  expect(result.current.amount).toBe(0)
  expect(post).toHaveBeenCalledTimes(1)
})

test.each(['0', 'NaN', '-1', '12.50x'])(
  '无效应付金额 %s 不能用于确认付款',
  async (data) => {
    vi.spyOn(api, 'post').mockResolvedValueOnce({
      data: { success: true, data },
    })
    const { result } = renderHook(usePayment)
    await act(async () => {
      expect(
        await result.current.calculatePaymentAmount(500, PAYMENT_TYPES.STRIPE)
      ).toBe(0)
    })
    expect(result.current.amount).toBe(0)
    expect(result.current.creditQuota).toBeUndefined()
  }
)

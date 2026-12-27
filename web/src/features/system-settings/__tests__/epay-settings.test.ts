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
import { describe, expect, it } from 'vitest'

import { buildEpayUpdate } from '../integrations/utils'

const original = {
  PayAddress: 'https://pay.example.com',
  EpayId: '123',
  EpaySignType: 'MD5' as const,
  EpayKey: '',
  EpayMerchantPrivateKey: '',
  EpayPlatformPublicKey: '',
}

describe('易支付签名配置', () => {
  it('切换到 RSA 时一次提交商户和双密钥，忽略隐藏的旧密钥', () => {
    expect(
      buildEpayUpdate(
        {
          ...original,
          PayAddress: 'https://pay.example.com/',
          EpayId: ' 234 ',
          EpaySignType: 'RSA',
          EpayKey: 'hidden',
          EpayMerchantPrivateKey: ' private ',
          EpayPlatformPublicKey: ' public ',
        },
        original
      )
    ).toEqual({
      EpayId: '234',
      'payment_setting.epay_sign_type': 'RSA',
      'payment_setting.epay_merchant_private_key': 'private',
      'payment_setting.epay_platform_public_key': 'public',
    })
  })

  it('留空沿用旧私钥，切回 MD5 时隐藏的 RSA 输入不参与提交', () => {
    const rsa = {
      ...original,
      EpaySignType: 'RSA' as const,
      EpayPlatformPublicKey: 'public',
    }
    expect(
      buildEpayUpdate({ ...rsa, EpayMerchantPrivateKey: '  ' }, rsa)
    ).toBeNull()
    expect(
      buildEpayUpdate(
        { ...original, EpayKey: ' new ', EpayMerchantPrivateKey: 'hidden' },
        rsa
      )
    ).toEqual({
      'payment_setting.epay_sign_type': 'MD5',
      EpayKey: 'new',
    })
  })
})

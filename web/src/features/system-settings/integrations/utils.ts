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
export function removeTrailingSlash(value: string) {
  const trimmed = value.trim()
  if (!trimmed) return ''
  return trimmed.replace(/\/+$/, '')
}

export function formatJsonForEditor(value: string) {
  const trimmed = value.trim()
  if (!trimmed) return ''
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2)
  } catch {
    return trimmed
  }
}

export function normalizeJsonForComparison(value: string) {
  const trimmed = value.trim()
  if (!trimmed) return ''
  try {
    return JSON.stringify(JSON.parse(trimmed))
  } catch {
    return trimmed
  }
}

function extractErrorPosition(
  error: unknown,
  jsonString: string
): { line?: number; column?: number } {
  if (!(error instanceof Error)) return {}

  const message = error.message
  const positionMatch = message.match(/at position (\d+)/i)

  if (positionMatch) {
    const position = Number.parseInt(positionMatch[1], 10)
    const lines = jsonString.slice(0, position).split('\n')
    return {
      line: lines.length,
      column: (lines.at(-1) ?? '').length + 1,
    }
  }

  const lineColMatch = message.match(/at line (\d+) column (\d+)/i)
  if (lineColMatch) {
    return {
      line: Number.parseInt(lineColMatch[1], 10),
      column: Number.parseInt(lineColMatch[2], 10),
    }
  }

  return {}
}

function formatJsonError(error: unknown, jsonString: string): string {
  if (!(error instanceof Error)) return 'Invalid JSON'

  const position = extractErrorPosition(error, jsonString)
  const message = error.message

  const isMissingCommaError =
    message.includes("Expected ','") ||
    message.includes('Expected property name') ||
    message.includes('Unexpected string')

  if (position.line && position.column) {
    let hint = ''
    if (isMissingCommaError && position.line > 1) {
      hint = ` (check line ${position.line - 1} for missing comma)`
    }
    return `Error at line ${position.line}, column ${position.column}: ${message}${hint}`
  }

  return message
}

export function isValidJson(
  value: string,
  predicate?: (parsed: unknown) => boolean
): boolean {
  const trimmed = value.trim()
  if (!trimmed) return true
  try {
    const parsed = JSON.parse(trimmed)
    if (predicate && !predicate(parsed)) {
      return false
    }
    return true
  } catch {
    return false
  }
}

export function getJsonError(
  value: string,
  predicate?: (parsed: unknown) => boolean
): string | null {
  const trimmed = value.trim()
  if (!trimmed) return null
  try {
    const parsed = JSON.parse(trimmed)
    if (predicate && !predicate(parsed)) {
      return 'JSON structure is invalid'
    }
    return null
  } catch (error) {
    return formatJsonError(error, trimmed)
  }
}

type EpaySettings = {
  PayAddress: string
  EpayId: string
  EpayKey: string
  EpaySignType: 'MD5' | 'RSA'
  EpayMerchantPrivateKey: string
  EpayPlatformPublicKey: string
}

// 一次提交商户与签名配置，忽略隐藏的密钥和留空的私钥。
export function buildEpayUpdate(values: EpaySettings, initial: EpaySettings) {
  const fields: Record<string, string> = {}
  const address = removeTrailingSlash(values.PayAddress)
  if (address !== removeTrailingSlash(initial.PayAddress)) {
    fields.PayAddress = address
  }
  if (values.EpayId.trim() !== initial.EpayId.trim()) {
    fields.EpayId = values.EpayId.trim()
  }
  if (values.EpaySignType !== initial.EpaySignType) {
    fields['payment_setting.epay_sign_type'] = values.EpaySignType
  }
  if (values.EpaySignType === 'RSA') {
    const privateKey = values.EpayMerchantPrivateKey.trim()
    if (privateKey) {
      fields['payment_setting.epay_merchant_private_key'] = privateKey
    }
    const publicKey = values.EpayPlatformPublicKey.trim()
    if (publicKey !== initial.EpayPlatformPublicKey.trim()) {
      fields['payment_setting.epay_platform_public_key'] = publicKey
    }
  } else if (values.EpayKey.trim()) {
    fields.EpayKey = values.EpayKey.trim()
  }
  return Object.keys(fields).length > 0 ? fields : null
}

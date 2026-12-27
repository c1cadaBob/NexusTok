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

import {
  CHANNEL_TYPE_NEW_API,
  CHANNEL_TYPE_OPTIONS,
  CHANNEL_TYPE_SUB2_API,
  MODEL_FETCHABLE_TYPES,
} from '../../constants'
import type { Channel } from '../../types'
import { CHANNEL_TYPE_ADVANCED_CUSTOM } from '../advanced-custom'
import {
  CHANNEL_FORM_DEFAULT_VALUES,
  buildProviderSettings,
  channelFormSchema,
  routingFormSchema,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
  transformFormDataToUpdatePayload,
} from '../channel-form'
import { getChannelTypeConfig } from '../channel-type-config'
import { getChannelTypeIcon, getKeyPromptForType } from '../channel-utils'

function newAPIForm(baseUrl: string) {
  return {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    name: 'New API upstream',
    type: CHANNEL_TYPE_NEW_API,
    base_url: baseUrl,
    key: 'test-key',
    models: 'gpt-5',
  }
}

describe('New API channel', () => {
  test.each([true, false])('无输出失败免扣费开关可保存和回显 %s', (enabled) => {
    const values = channelFormSchema.parse({
      ...newAPIForm('https://upstream.example'),
      no_charge_empty_failure: enabled,
    })
    expect(CHANNEL_FORM_DEFAULT_VALUES.no_charge_empty_failure).toBe(false)
    const created = transformFormDataToCreatePayload(values)
    const updated = transformFormDataToUpdatePayload(values, 42)
    for (const setting of [created.channel.setting, updated.setting]) {
      expect(JSON.parse(setting ?? '{}').no_charge_empty_failure).toBe(
        enabled ? true : undefined
      )
      const defaults = transformChannelToFormDefaults({
        ...created.channel,
        setting,
        group: 'default',
        channel_info: { multi_key_mode: 'random' },
      } as unknown as Channel)
      expect(defaults.no_charge_empty_failure).toBe(enabled)
    }
  })

  test('registers selection, ordering, model discovery, and icon metadata', () => {
    const option = CHANNEL_TYPE_OPTIONS.find(
      (item) => item.value === CHANNEL_TYPE_NEW_API
    )

    expect(option).toEqual({
      value: CHANNEL_TYPE_NEW_API,
      label: 'New API',
    })
    expect(
      CHANNEL_TYPE_OPTIONS.findIndex(
        (item) => item.value === CHANNEL_TYPE_NEW_API
      ) + 1
    ).toBe(CHANNEL_TYPE_OPTIONS.findIndex((item) => item.value === 58))
    expect(MODEL_FETCHABLE_TYPES.has(CHANNEL_TYPE_NEW_API)).toBe(true)
    expect(getChannelTypeIcon(CHANNEL_TYPE_NEW_API)).toBe('NewAPI')
    expect(getKeyPromptForType(CHANNEL_TYPE_NEW_API)).toBe(
      'Enter API key for this channel'
    )
    expect(getChannelTypeConfig(CHANNEL_TYPE_NEW_API).icon).toBe('NewAPI')
  })

  test('requires a non-blank Base URL', () => {
    const blankResult = channelFormSchema.safeParse(newAPIForm('  '))

    expect(blankResult.success).toBe(false)
    if (!blankResult.success) {
      expect(
        blankResult.error.issues.some(
          (issue) =>
            issue.path[0] === 'base_url' &&
            issue.message === 'Base URL is required for this channel type'
        )
      ).toBe(true)
    }

    expect(
      channelFormSchema.safeParse(newAPIForm('https://nexustok.example'))
        .success
    ).toBe(true)
  })

  test('keeps Sub2API Base URL validation unchanged', () => {
    const result = channelFormSchema.safeParse({
      ...newAPIForm(''),
      type: 59,
    })

    expect(result.success).toBe(true)
  })

  test('validates platform site fields and derives NewAPI from the channel type', () => {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Synthetic platform site',
      type: CHANNEL_TYPE_NEW_API,
      upstream_kind: 'platform_site',
      platform_site_auth_type: 'password',
      platform_site_username: 'synthetic-user',
      platform_site_password: 'synthetic-password',
      base_url: 'https://upstream.example',
      models: 'gpt-4o',
      platform_site_recharge_amount: 1,
      platform_site_credited_amount: 10,
    })

    expect(result.success).toBe(true)
    if (!result.success) return

    const payload = transformFormDataToCreatePayload(result.data)
    expect(payload.channel.upstream_kind).toBe('platform_site')
    expect(payload.platform_site).toMatchObject({
      platform: 'newapi',
      base_url: 'https://upstream.example',
      recharge_amount: 1,
      credited_amount: 10,
    })
    expect(payload.platform_site?.conversion_ratio).toBeUndefined()
  })

  test('sends an explicit platform ratio only after a manual override', () => {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Manual ratio site',
      type: CHANNEL_TYPE_NEW_API,
      upstream_kind: 'platform_site',
      base_url: 'https://upstream.example',
      models: 'gpt-4o',
      platform_site_recharge_amount: 1,
      platform_site_credited_amount: 10,
      platform_site_conversion_ratio: 1,
      platform_site_conversion_ratio_override: true,
    })

    expect(result.success).toBe(true)
    if (!result.success) return

    const payload = transformFormDataToCreatePayload(result.data)
    expect(payload.platform_site?.conversion_ratio).toBe(1)
  })

  test('sends only the one-time authentication flow ID for password updates', () => {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Updated Sub2API site',
      type: CHANNEL_TYPE_SUB2_API,
      upstream_kind: 'platform_site',
      platform_site_auth_type: 'password',
      platform_site_auth_flow_id: 'flow-123',
      platform_site_username: 'operator@example.com',
      platform_site_password: 'synthetic-password',
      base_url: 'https://upstream.example',
      platform_site_recharge_amount: 1,
      platform_site_credited_amount: 1,
    })

    expect(result.success).toBe(true)
    if (!result.success) return

    const payload = transformFormDataToUpdatePayload(result.data, 42)
    expect(payload.platform_site).toMatchObject({
      platform: 'sub2api',
      auth_type: 'password',
      auth_flow_id: 'flow-123',
    })
    expect(payload.platform_site?.username).toBeUndefined()
    expect(payload.platform_site?.password).toBeUndefined()
  })

  test('sends the last successful username while leaving an unchanged password blank', () => {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Existing NewAPI site',
      type: CHANNEL_TYPE_NEW_API,
      upstream_kind: 'platform_site',
      platform_site_auth_type: 'password',
      platform_site_username: 'operator',
      platform_site_password: '',
      base_url: 'https://upstream.example',
      platform_site_recharge_amount: 0,
      platform_site_credited_amount: 0,
    })

    expect(result.success).toBe(true)
    if (!result.success) return

    const payload = transformFormDataToUpdatePayload(result.data, 43)
    expect(payload.platform_site).toMatchObject({
      platform: 'newapi',
      auth_type: 'password',
      username: 'operator',
    })
    expect(payload.platform_site?.password).toBeUndefined()
  })

  test('restricts platform sites to NewAPI and Sub2API channel types', () => {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Invalid platform site',
      type: 1,
      upstream_kind: 'platform_site',
      base_url: 'https://upstream.example',
      models: 'gpt-4o',
    })

    expect(result.success).toBe(false)
    if (!result.success) {
      expect(
        result.error.issues.some(
          (issue) =>
            issue.path[0] === 'type' &&
            issue.message === '平台站点仅支持 NewAPI 或 Sub2API'
        )
      ).toBe(true)
    }
  })

  test('supports automatic configuration for Sub2API without manual credentials', () => {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Synthetic Sub2API site',
      type: CHANNEL_TYPE_SUB2_API,
      upstream_kind: 'platform_site',
      platform_site_auth_type: 'auto',
      platform_site_capture_id: 'capture-123',
      base_url: 'https://upstream.example',
      models: 'gpt-4o',
      platform_site_recharge_amount: 1,
      platform_site_credited_amount: 1,
    })

    expect(result.success).toBe(true)
  })

  test('sends only capture_id for automatic platform authentication', () => {
    const payload = transformFormDataToCreatePayload({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Captured platform site',
      type: CHANNEL_TYPE_SUB2_API,
      upstream_kind: 'platform_site',
      platform_site_auth_type: 'auto',
      platform_site_capture_id: 'capture-123',
      base_url: 'http://127.0.0.1:8080',
      models: 'gpt-4o',
      platform_site_recharge_amount: 1,
      platform_site_credited_amount: 1,
    })

    expect(payload.platform_site).toMatchObject({
      auth_type: 'auto',
      capture_id: 'capture-123',
    })
    expect(payload.platform_site?.access_token).toBeUndefined()
    expect(payload.platform_site?.admin_key).toBeUndefined()
    expect(payload.platform_site?.cookie).toBeUndefined()
  })

  test('derives the platform payload from the selected channel type', () => {
    const payload = transformFormDataToCreatePayload({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Sub2API site derived at submit',
      type: CHANNEL_TYPE_SUB2_API,
      upstream_kind: 'platform_site',
      platform_site_auth_type: 'password',
      platform_site_username: 'operator@example.com',
      platform_site_password: 'synthetic-password',
      base_url: 'https://upstream.example',
      platform_site_recharge_amount: 1,
      platform_site_credited_amount: 1,
    })

    expect(payload.channel.type).toBe(CHANNEL_TYPE_SUB2_API)
    expect(payload.platform_site?.platform).toBe('sub2api')
  })

  test('preserves an explicit zero conversion ratio for free official keys', () => {
    const defaults = transformChannelToFormDefaults({
      ...newAPIForm('https://upstream.example'),
      group: 'default',
      channel_info: {
        multi_key_mode: 'random',
      },
      conversion_ratio: 0,
    } as unknown as Channel)

    expect(defaults.conversion_ratio).toBe(0)
  })
})

test('仅编辑路由时校验可写字段，允许省略被隐藏的渠道配置', () => {
  const form = {
    ...newAPIForm(''),
    type: CHANNEL_TYPE_ADVANCED_CUSTOM,
    advanced_custom: '',
    key: '',
    group: ['default'],
  }
  expect(channelFormSchema.safeParse(form).success).toBe(false)
  expect(routingFormSchema.safeParse(form).success).toBe(true)
  for (const invalid of [
    { name: '' },
    { group: [] },
    { models: ' ' },
    { key_priority: 100 },
  ]) {
    expect(routingFormSchema.safeParse({ ...form, ...invalid }).success).toBe(
      false
    )
  }
  expect(
    routingFormSchema.safeParse({
      ...form,
      type: CHANNEL_TYPE_NEW_API,
      upstream_kind: 'platform_site',
      models: '',
    }).success
  ).toBe(true)
})

test('提供商路由与实例顺序可回显，切换普通渠道不携带提供商配置', () => {
  const values = channelFormSchema.parse({
    ...newAPIForm('https://upstream.example'),
    type: 61,
    task_plugin_key: 'openai-provider',
    plugin_routes: { '/v1/chat/completions|chat': false, '/v1/models': true },
    request_plugins: ['second', 'first'],
    plugin_config: '{"mode":"fast"}',
  })
  const created = transformFormDataToCreatePayload(values)
  const defaults = transformChannelToFormDefaults({
    ...created.channel,
    group: 'default',
    channel_info: { multi_key_mode: 'random' },
  } as unknown as Channel)
  expect(defaults.plugin_routes).toEqual(values.plugin_routes)
  expect(defaults.request_plugins).toEqual(['second', 'first'])
  expect(JSON.parse(defaults.plugin_config ?? '{}')).toEqual({ mode: 'fast' })
  const updated = transformFormDataToUpdatePayload(
    { ...values, type: CHANNEL_TYPE_NEW_API },
    42
  )
  const setting = JSON.parse(updated.setting ?? '{}')
  expect(setting.plugin_config).toBeUndefined()
  expect(setting.plugin_routes).toBeUndefined()
  expect(setting.request_plugins).toEqual(['second', 'first'])
  expect(
    channelFormSchema.safeParse({ ...values, plugin_config: '[]' }).success
  ).toBe(false)
})

test('模型预览与保存使用同一份提供商配置，普通渠道不提交隐藏配置', () => {
  const values = channelFormSchema.parse({
    ...newAPIForm('https://upstream.example'),
    type: 61,
    task_plugin_key: 'preview-models',
    plugin_routes: { '/v1/models': true },
    plugin_config: '{"region":"zone","flag":false}',
  })
  const settings = buildProviderSettings(values)
  expect(settings).toEqual({
    task_plugin_key: 'preview-models',
    plugin_routes: { '/v1/models': true },
    plugin_config: { region: 'zone', flag: false },
  })
  const created = transformFormDataToCreatePayload(values)
  expect(JSON.parse(created.channel.setting ?? '{}')).toMatchObject(settings)
  expect(
    buildProviderSettings({ ...values, type: CHANNEL_TYPE_NEW_API })
  ).toEqual({})
  expect(() =>
    buildProviderSettings({ ...values, plugin_config: '[]' })
  ).toThrow()
})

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
import { z } from 'zod'

// ============================================================================
// Channel Schema & Types
// ============================================================================

export const channelInfoSchema = z.object({
  is_multi_key: z.boolean().default(false),
  multi_key_size: z.number().default(0),
  multi_key_status_list: z.record(z.string(), z.number()).optional(),
  multi_key_disabled_reason: z.record(z.string(), z.string()).optional(),
  multi_key_disabled_time: z.record(z.string(), z.number()).optional(),
  multi_key_polling_index: z.number().default(0),
  multi_key_mode: z.enum(['random', 'polling']).default('random'),
})

export type ChannelInfo = z.infer<typeof channelInfoSchema>

export const channelSchema = z.object({
  id: z.number(),
  type: z.number(),
  upstream_kind: z
    .enum(['key_channel', 'platform_site'])
    .default('key_channel'),
  key_priority: z.number().nullish(),
  conversion_ratio: z.number().nullish(),
  key_weight_override: z.number().nullish(),
  key: z.string(),
  openai_organization: z.string().nullish(),
  test_model: z.string().nullish(),
  status: z.number(), // 1: enabled, 0: manual disabled, 2: auto disabled
  name: z.string(),
  weight: z.number().nullish(),
  created_time: z.number(),
  test_time: z.number(),
  response_time: z.number(), // in milliseconds
  base_url: z.string().nullish(),
  other: z.string().default(''),
  balance: z.number().default(0), // in USD
  balance_updated_time: z.number(),
  models: z.string().default(''),
  standard_models: z.array(z.string()).optional(),
  alias_targets: z.record(z.string(), z.string()).optional(),
  model_ratio: z.number().nullish(),
  group: z.string().default('default'),
  used_quota: z.number().default(0),
  model_mapping: z.string().nullish(),
  status_code_mapping: z.string().nullish(),
  priority: z.number().nullish(),
  auto_ban: z.number().nullish(),
  other_info: z.string().default(''),
  tag: z.string().nullish(),
  setting: z.string().nullish(),
  param_override: z.string().nullish(),
  has_param_override: z.boolean().optional(),
  header_override: z.string().nullish(),
  remark: z.string().default(''),
  max_input_tokens: z.number().default(0),
  channel_info: channelInfoSchema.default({
    is_multi_key: false,
    multi_key_size: 0,
    multi_key_polling_index: 0,
    multi_key_mode: 'random',
  }),
  settings: z.string().default('{}'), // other_settings JSON
})

export type Channel = z.infer<typeof channelSchema> & {
  children?: Channel[]
  is_upstream_key?: boolean
  upstream_key?: UpstreamKey
  upstream_keys?: UpstreamKey[]
  upstream_site_status?: UpstreamSiteStatus
  parent_channel_id?: number
  upstream_group?: string
}

// ============================================================================
// Channel Settings Types
// ============================================================================

export interface ChannelSettings {
  task_plugin_key?: string
  force_format?: boolean
  thinking_to_content?: boolean
  no_charge_empty_failure?: boolean
  proxy?: string
  pass_through_body_enabled?: boolean
  system_prompt?: string
  system_prompt_override?: boolean
  http_protocol?: 'auto' | 'http1' | string
  http2_connection_shards?: number
}

export interface ChannelOtherSettings {
  azure_responses_version?: string
  vertex_key_type?: 'json' | 'api_key'
  openrouter_enterprise?: boolean
  aws_key_type?: 'ak_sk' | 'api_key'
  allow_service_tier?: boolean
  disable_store?: boolean
  allow_safety_identifier?: boolean
  allow_include_obfuscation?: boolean
  allow_inference_geo?: boolean
  allow_speed?: boolean
  claude_beta_query?: boolean
  disable_task_polling_sleep?: boolean
  upstream_model_update_check_enabled?: boolean
  upstream_model_update_auto_sync_enabled?: boolean
  upstream_model_update_ignored_models?: string[]
  upstream_model_update_last_check_time?: number
  upstream_model_update_last_detected_models?: string[]
  advanced_custom?: AdvancedCustomConfig
}

export interface AdvancedCustomConfig {
  advanced_routes?: AdvancedCustomRoute[]
}

export interface AdvancedCustomRoute {
  incoming_path?: string
  upstream_path?: string
  converter?: AdvancedCustomConverter
  models?: string[]
  auth?: AdvancedCustomRouteAuth
}

export interface AdvancedCustomRouteAuth {
  type?: AdvancedCustomAuthType
  name?: string
  value?: string
}

export type AdvancedCustomConverter =
  | 'none'
  | 'anthropic_messages_to_openai_chat_completions'
  | 'openai_chat_completions_to_anthropic_messages'
  | 'openai_chat_completions_to_openai_responses'
  | 'openai_responses_to_openai_chat_completions'
  | 'openai_responses_to_gemini_generate_content'
  | 'gemini_generate_content_to_openai_chat_completions'
  | 'openai_chat_completions_to_gemini_generate_content'

export type AdvancedCustomAuthType = 'none' | 'header' | 'query'

// ============================================================================
// API Response Types
// ============================================================================

export interface GetChannelsResponse {
  success: boolean
  message?: string
  data?: {
    items: Channel[]
    total: number
    page: number
    page_size: number
    type_counts?: Record<string, number>
  }
}

export interface SearchChannelsResponse {
  success: boolean
  message?: string
  data?: {
    items: Channel[]
    total: number
    type_counts?: Record<string, number>
  }
}

export interface GetChannelResponse {
  success: boolean
  message?: string
  data?: Channel
}

export interface ChannelOpsResponse {
  success: boolean
  message?: string
  data?: {
    retry_times: number
  }
}

export interface ChannelTestResponse {
  success: boolean
  message?: string
  error_code?: string
  time?: number
  data?: {
    response_time?: number
    error?: string
  }
}

export interface ChannelBalanceResponse {
  success: boolean
  message?: string
  balance?: number
  used_quota?: number
  balance_updated_time?: number
  sync_status?: string
  last_sync_at?: number
  last_sync_error?: string
  key_count?: number
  routable_key_count?: number
  currency?: string
  raw_response?: string
}

export interface FetchModelsResponse {
  success: boolean
  message?: string
  data?: string[]
}

export interface CopyChannelResponse {
  success: boolean
  message?: string
  data?: {
    id: number
  }
}

// ============================================================================
// Multi-Key Management Types
// ============================================================================

export interface KeyStatus {
  index: number
  key_id?: number
  status: number // 1: enabled, 2: manual disabled, 3: auto disabled
  disabled_time?: number
  reason?: string
  key_preview?: string
  key_priority?: number
  weight?: number
  auto_weight?: number
  health_status?: 'disabled' | 'enabled' | 'normal' | 'degraded' | 'invalid'
  health_reason?: string
  health_sample_count?: number
  health_success_count?: number
  health_first_latency_ms?: number
  health_samples?: RoutingKeyHealthSample[]
  recovery_phase?: 'probing' | 'confirming'
  recovery_next_test_at?: number
  recovery_last_test_at?: number
  recovery_confirmations_done?: number
  recovery_confirmations_total?: number
  last_used_at?: number
}

export interface RoutingKeyHealthSample {
  success: boolean
  first_latency_ms: number
  created_at: number
  error_summary?: string
}

export type MultiKeyConfirmAction = {
  type:
    | 'enable'
    | 'disable'
    | 'delete'
    | 'enable-all'
    | 'disable-all'
    | 'delete-disabled'
  keyIndex?: number
  keyId?: number
}

export interface MultiKeyStatusResponse {
  success: boolean
  message?: string
  data?: {
    keys: KeyStatus[]
    total: number
    page: number
    page_size: number
    total_pages: number
    enabled_count: number
    manual_disabled_count: number
    auto_disabled_count: number
  }
}

// ============================================================================
// API Request Parameters
// ============================================================================

export type ChannelSortBy =
  | 'id'
  | 'name'
  | 'priority'
  | 'balance'
  | 'response_time'
  | 'test_time'
  | 'model_ratio'

export type ChannelSortOrder = 'asc' | 'desc'

export interface GetChannelsParams {
  p?: number
  page_size?: number
  status?: string // 'enabled', 'disabled', or empty for all
  type?: number
  group?: string
  model?: string
  id_sort?: boolean
  tag_mode?: boolean
  sort_by?: ChannelSortBy
  sort_order?: ChannelSortOrder
}

export interface SearchChannelsParams {
  keyword?: string
  group?: string
  model?: string
  status?: string
  type?: number
  id_sort?: boolean
  tag_mode?: boolean
  sort_by?: ChannelSortBy
  sort_order?: ChannelSortOrder
  p?: number
  page_size?: number
}

export interface ChannelTestParams {
  test_model?: string
  key_id?: number
  upstream_key_id?: number
}

export interface CopyChannelParams {
  suffix?: string
  reset_balance?: boolean
}

export interface MultiKeyManageParams {
  channel_id: number
  action:
    | 'get_key_status'
    | 'disable_key'
    | 'enable_key'
    | 'enable_all_keys'
    | 'disable_all_keys'
    | 'delete_key'
    | 'delete_disabled_keys'
    | 'update_key'
  key_id?: number
  key_index?: number
  key_priority?: number
  weight_override?: number
  clear_weight?: boolean
  page?: number
  page_size?: number
  status?: number // 1=enabled, 2=manual_disabled, 3=auto_disabled
}

export interface BatchDeleteParams {
  ids: number[]
}

export interface BatchSetTagParams {
  ids: number[]
  tag: string | null
}

export interface TagOperationParams {
  tag: string
  new_tag?: string
  priority?: number
  weight?: number
  model_mapping?: string
  models?: string
  groups?: string
}

// ============================================================================
// Form Data Types
// ============================================================================

export interface ChannelFormData {
  name: string
  type: number
  base_url: string
  key: string
  openai_organization?: string
  models: string
  group: string
  model_mapping?: string
  priority?: number
  weight?: number
  test_model?: string
  auto_ban?: number
  status: number
  status_code_mapping?: string
  tag?: string
  remark?: string
  setting?: string
  param_override?: string
  header_override?: string
  settings?: string
  other?: string
  // Multi-key specific
  multi_key_mode?: 'single' | 'batch' | 'multi_to_single'
  multi_key_type?: 'random' | 'polling'
  batch_add_set_key_prefix_2_name?: boolean
}

// ============================================================================
// Add Channel Request (special structure)
// ============================================================================

export interface AddChannelRequest {
  mode: 'single' | 'batch' | 'multi_to_single'
  multi_key_mode?: 'random' | 'polling'
  batch_add_set_key_prefix_2_name?: boolean
  channel: Partial<Channel>
  platform_site?: PlatformSiteInput
}

export type UpstreamKind = 'key_channel' | 'platform_site'
export type UpstreamAuthType =
  | 'password'
  | 'access_token'
  | 'admin_key'
  | 'cookie'
export type PlatformSiteCaptureAuthType =
  | 'auto'
  | Exclude<UpstreamAuthType, 'password'>

export interface PlatformSiteInput {
  platform?: 'newapi' | 'sub2api'
  base_url: string
  relay_base_url?: string
  auth_type: UpstreamAuthType | 'auto'
  auth_flow_id?: string
  capture_id?: string
  username?: string
  password?: string
  user_id?: string
  access_token?: string
  refresh_token?: string
  token_expires_at?: number
  token_type?: string
  session_id?: string
  session_current?: boolean
  admin_key?: string
  cookie?: string
  recharge_amount: number
  credited_amount: number
  conversion_ratio?: number
}

export interface UpstreamSiteStatus {
  channel_id: number
  platform: string
  base_url: string
  management_url?: string
  relay_base_url?: string
  auth_type: UpstreamAuthType
  username?: string
  auth_status?: PlatformSiteAuthStatus
  auth_status_reason?: string
  recharge_amount: number
  credited_amount: number
  conversion_ratio: number
  balance: number
  used_quota: number
  balance_updated_time: number
  sync_status: string
  last_sync_at: number
  last_sync_error?: string
  consecutive_failures: number
  key_count?: number
  routable_key_count?: number
  snapshot_usable?: boolean
  using_last_snapshot?: boolean
  credential_available?: boolean
  needs_credential_save?: boolean
  routable?: boolean
  availability_reason?: string
}

export type PlatformSiteAuthStatus =
  | 'authenticated'
  | 'two_factor_required'
  | 'secure_verification_required'
  | 'credentials_invalid'
  | 'login_agreement_required'
  | 'expired'
  | 'reauth_required'
  | 'session_limit'
  | 'rate_limited'

export interface PlatformSiteAuthFlowStartRequest {
  platform: 'newapi' | 'sub2api'
  base_url: string
  auth_type: 'password'
  username: string
  password: string
  channel_id?: number
}

export interface PlatformSiteAuthFlowVerifyRequest {
  code: string
}

export interface PlatformSiteAuthFlowResponse {
  success: boolean
  message?: string
  data?: {
    flow_id: string
    status: PlatformSiteAuthStatus
    expires_at: number
    platform: string
    base_url: string
    channel_id?: number
    methods?: string[]
    attempts?: number
    code_attempts?: number
    auth_type?: UpstreamAuthType
    token_type?: string
    token_expires_at?: number
    user_id?: string
    username?: string
  }
}

export interface PlatformSiteResourceIdentity {
  platform_user_id: string
  username: string
  email: string
  display_name: string
  role: string
  current_group: string
  status: string
  quota_unit: string
  balance: number
  used_quota: number
  current_value_at: number
  snapshot_value_at: number
  source_endpoint: string
  upstream_updated_at: number
  last_sync_at: number
}

export interface PlatformSiteResourceGroup {
  external_id: string
  name: string
  ratio: number
  available: boolean
  usable: boolean
  source_endpoint: string
  upstream_updated_at: number
  last_sync_at: number
}

export interface PlatformSiteResourceEndpointCapability {
  protocol: string
  http_method: string
  path: string
  supported: boolean
  source_data?: string
  last_confirmed_at: number
}

export interface PlatformSiteResourceEndpoint {
  management_url: string
  relay_url: string
  models_url: string
  pricing_url: string
  usage_url: string
  token_url: string
  admin_url: string
  openai_url: string
  claude_url: string
  gemini_url: string
  responses_url: string
  source: string
  discovery_method: string
  enabled: boolean
  last_confirmed_at: number
  capabilities: PlatformSiteResourceEndpointCapability[]
}

export interface PlatformSiteResourceSync {
  resource_type: string
  status: string
  attempted_at: number
  succeeded_at: number
  source_endpoint: string
  record_count: number
  failure_reason?: string
  partial: boolean
  requires_security_verification: boolean
  using_snapshot: boolean
}

export interface PlatformSiteResources {
  channel_id: number
  platform: string
  management_base_url: string
  relay_base_url: string
  balance: number
  used_quota: number
  identity?: PlatformSiteResourceIdentity
  groups: PlatformSiteResourceGroup[]
  endpoint?: PlatformSiteResourceEndpoint
  resource_syncs: PlatformSiteResourceSync[]
  keys: UpstreamKey[]
  key_count: number
  routable_key_count: number
  sync_status: string
  last_sync_at: number
  using_last_snapshot: boolean
  auth_status?: PlatformSiteAuthStatus
  auth_status_reason?: string
}

export interface PlatformSiteResourcesResponse {
  success: boolean
  message?: string
  data?: PlatformSiteResources
}

export interface UpstreamKey {
  standard_models?: string[]
  alias_targets?: Record<string, string>
  id: number
  key_id: number
  channel_id: number
  external_id: string
  name: string
  key_preview?: string
  models: string[]
  allowed_models?: string[] | null
  models_synced: boolean
  key_priority: number
  source_conversion_ratio: number
  conversion_ratio: number
  conversion_ratio_override?: number | null
  weight: number
  auto_weight: number
  weight_override?: number | null
  used_quota?: number
  remain_quota?: number | null
  expires_at?: string | null
  status: number
  disabled_reason?: string
  last_sync_at: number
  last_used_at?: number
  routable?: boolean
  availability_reason?: string
  snapshot_only?: boolean
  credential_unavailable?: boolean
  health_status?: 'disabled' | 'enabled' | 'normal' | 'degraded' | 'invalid'
  health_reason?: string
  health_sample_count?: number
  health_success_count?: number
  health_first_latency_ms?: number
  health_samples?: RoutingKeyHealthSample[]
  recovery_phase?: 'probing' | 'confirming'
  recovery_next_test_at?: number
  recovery_last_test_at?: number
  recovery_confirmations_done?: number
  recovery_confirmations_total?: number
}

export interface UpstreamSiteStatusResponse {
  success: boolean
  message?: string
  data?: UpstreamSiteStatus
}

export interface PlatformSiteCaptureStartRequest {
  platform: 'newapi' | 'sub2api'
  base_url: string
  auth_type: PlatformSiteCaptureAuthType
  channel_id?: number
  return_url?: string
}

export interface PlatformSiteCaptureCompletePayload {
  capture_secret: string
  capture_source?: 'capture_helper' | 'capture_bridge'
  helper_version?: string
  platform?: string
  auth_type?: PlatformSiteCaptureAuthType
  base_url?: string
  management_base_url?: string
  relay_base_url?: string
  api_base_url?: string
  origin?: string
  access_token?: string
  refresh_token?: string
  admin_key?: string
  cookie?: string
  session_id?: string
  user_id?: string
  username?: string
  email?: string
  token_expires_at?: number
  expires_in?: number
  diagnostics?: PlatformSiteCaptureDiagnostics
}

export interface PlatformSiteCaptureSummary {
  platform: string
  auth_type: Exclude<PlatformSiteCaptureAuthType, 'auto'>
  base_url: string
  management_base_url?: string
  relay_base_url?: string
  api_base_url?: string
  origin: string
  access_token_masked?: string
  refresh_token_present?: boolean
  admin_key_present?: boolean
  cookie_present?: boolean
  user_id?: string
  username?: string
  email?: string
  token_expires_at?: number
  captured_at?: number
  capture_source?: string
  diagnostics?: PlatformSiteCaptureDiagnostics
}

export interface PlatformSiteCaptureDiagnostics {
  source?: string
  helper_version?: string
  helper_required_version?: string
  page_origin?: string
  api_base_url_seen?: string
  local_storage_keys?: string[]
  session_storage_keys?: string[]
  auth_token_present?: boolean
  access_token_present?: boolean
  refresh_token_present?: boolean
  admin_key_present?: boolean
  cookie_present?: boolean
  oauth_hash_token_present?: boolean
  auth_client_id_present?: boolean
  auth_user_verified?: boolean
  admin_key_verified?: boolean
  auth_me_path?: string
  admin_verification_path?: string
  browser_session_restore_path?: string
  browser_session_restore_status?: string
  browser_session_restore_message?: string
  failure_stage?: string
  failure_reason?: string
  verification_endpoints?: string[]
}

export interface PlatformSiteCaptureStartResponse {
  success: boolean
  message?: string
  data?: {
    capture_id: string
    expires_at: number
    platform: string
    base_url: string
    auth_type: PlatformSiteCaptureAuthType
    origin: string
    userscript_url: string
    capture_bridge_url?: string
    helper_install_url: string
    handoff_url: string
    login_url: string
    helper_version?: string
    helper_required_version?: string
    helper_status_message?: string
    return_url?: string
  }
}

export interface PlatformSiteCaptureStatusResponse {
  success: boolean
  message?: string
  data?: {
    capture_id: string
    status: 'pending' | 'completed' | 'failed'
    message?: string
    expires_at: number
    platform: string
    base_url: string
    auth_type: PlatformSiteCaptureAuthType
    origin: string
    userscript_url?: string
    capture_bridge_url?: string
    helper_install_url?: string
    handoff_url?: string
    login_url?: string
    helper_version?: string
    helper_required_version?: string
    helper_status_message?: string
    return_url?: string
    summary?: PlatformSiteCaptureSummary
    diagnostics?: PlatformSiteCaptureDiagnostics
  }
}

export interface UpstreamKeysResponse {
  success: boolean
  message?: string
  data?: {
    items: UpstreamKey[]
    total: number
  }
}

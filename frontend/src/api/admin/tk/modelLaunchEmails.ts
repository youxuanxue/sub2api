/**
 * TokenKey Admin Model Launch Email Studio API client (CLAUDE.md §5 companion file).
 */

import { apiClient } from '../../client'

export interface ModelLaunchEmailSkin {
  id: string
  code: string
  name_zh: string
  name_en: string
  benchmark_note: string
  canvas_bg: string
  card_bg: string
  border: string
  ink: string
  sub_ink: string
  muted: string
  primary: string
  primary_ink: string
  accent: string
  pill_bg: string
  pill_text: string
  price_card_bg: string
  code_bg: string
  banner_bg: string
}

export interface ModelLaunchMetric {
  value: string
  label: string
  sub?: string
}

export interface ModelLaunchCardItem {
  model_id: string
  display_name: string
  vendor: string
  badge: string
  summary: string
  input_per_1m: string
  output_per_1m: string
  cache_read_per_1m?: string
  cache_savings_label?: string
  context_window_label?: string
  max_output_label?: string
  tags?: string[]
}

export interface ModelLaunchEmailDraft {
  id: string
  name: string
  built_in?: boolean
  skin_id: string
  brand: 'auto' | 'tokenkey' | 'callmodel'
  locale: 'zh' | 'en'
  eyebrow: string
  subject: string
  preheader: string
  headline: string
  intro: string
  metrics: ModelLaunchMetric[]
  models: ModelLaunchCardItem[]
  quickstart_note: string
  cta_label: string
  cta_url: string
  updated_at?: string
}

export type ModelLaunchAudience = 'all_customers' | 'recharged_or_paid' | 'trust_whitelisted_only'

export interface ModelLaunchRecipientFilterInput {
  audience: ModelLaunchAudience
  exclude_admins?: boolean
  exclude_internal_domains?: boolean
  check_mx?: boolean
}

export interface ModelLaunchRecipientAuditResult {
  audience: ModelLaunchAudience
  total_active_users: number
  audience_matched_users: number
  eligible_count: number
  filtered_admin_count: number
  filtered_placeholder_count: number
  filtered_unsubscribed_count: number
  filtered_invalid_or_mx_count: number
  filtered_blacklisted_count: number
  console_only_users_count: number
  masked_samples: string[]
}

export interface ModelLaunchCampaignRecord {
  campaign_id: string
  draft_id?: string
  subject: string
  skin_id: string
  audience: string
  status: 'sending' | 'completed' | 'partial_failed' | 'failed'
  total_eligible: number
  sent_count: number
  skipped_count: number
  failed_count: number
  announcement_id?: number
  last_error?: string
  started_at: string
  completed_at?: string
}

export interface ModelLaunchStudioStateResponse {
  skins: ModelLaunchEmailSkin[]
  drafts: ModelLaunchEmailDraft[]
  campaigns: ModelLaunchCampaignRecord[]
  smtp_configured: boolean
  smtp_from_name: string
  site_name: string
}

export interface ModelLaunchPreviewResponse {
  subject: string
  html: string
  byte_length: number
  announcement_title: string
  announcement_markdown: string
}

export async function getState(): Promise<ModelLaunchStudioStateResponse> {
  const { data } = await apiClient.get<ModelLaunchStudioStateResponse>('/admin/model-launch-emails/state')
  return data
}

export async function saveDraft(
  draft: ModelLaunchEmailDraft
): Promise<{ drafts: ModelLaunchEmailDraft[]; saved: ModelLaunchEmailDraft }> {
  const { data } = await apiClient.post<{ drafts: ModelLaunchEmailDraft[]; saved: ModelLaunchEmailDraft }>(
    '/admin/model-launch-emails/drafts',
    draft
  )
  return data
}

export async function deleteDraft(id: string): Promise<{ drafts: ModelLaunchEmailDraft[] }> {
  const { data } = await apiClient.delete<{ drafts: ModelLaunchEmailDraft[] }>(
    `/admin/model-launch-emails/drafts/${encodeURIComponent(id)}`
  )
  return data
}

export async function previewEmail(draft: ModelLaunchEmailDraft): Promise<ModelLaunchPreviewResponse> {
  const { data } = await apiClient.post<ModelLaunchPreviewResponse>('/admin/model-launch-emails/preview', draft)
  return data
}

export async function previewRecipients(
  filter: ModelLaunchRecipientFilterInput
): Promise<ModelLaunchRecipientAuditResult> {
  const { data } = await apiClient.post<ModelLaunchRecipientAuditResult>(
    '/admin/model-launch-emails/recipients-preview',
    filter
  )
  return data
}

export async function sendTestEmail(
  testEmail: string,
  draft: ModelLaunchEmailDraft
): Promise<{ sent_to: string; subject: string; byte_length: number }> {
  const { data } = await apiClient.post<{ sent_to: string; subject: string; byte_length: number }>(
    '/admin/model-launch-emails/send-test',
    {
      test_email: testEmail,
      draft
    }
  )
  return data
}

export async function sendBroadcast(payload: {
  campaign_id?: string
  confirm: boolean
  sync_announcement: boolean
  announcement_notify_mode?: 'silent' | 'popup'
  filter: ModelLaunchRecipientFilterInput
  draft: ModelLaunchEmailDraft
}): Promise<{ campaign: ModelLaunchCampaignRecord; audit: ModelLaunchRecipientAuditResult }> {
  const { data } = await apiClient.post<{
    campaign: ModelLaunchCampaignRecord
    audit: ModelLaunchRecipientAuditResult
  }>('/admin/model-launch-emails/send', payload)
  return data
}

const modelLaunchEmailsAPI = {
  getState,
  saveDraft,
  deleteDraft,
  previewEmail,
  previewRecipients,
  sendTestEmail,
  sendBroadcast
}

export default modelLaunchEmailsAPI

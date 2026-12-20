/**
 * Sub-Account Management API endpoints (tk_123)
 * Single-level enterprise master-to-sub-account self-service console.
 */

import { apiClient } from './client'

export type SubAccountPeriod = 'today' | 'week' | 'month' | 'all'

export interface SubAccountUsageStats {
  user_id: number
  request_count: number
  total_tokens: number
  total_cost: number
  actual_cost: number
  active_api_keys: number
  last_used_at?: string | null
}

export interface SubAccountItem {
  id: number
  parent_user_id: number
  email: string
  username: string
  notes: string
  status: 'active' | 'disabled'
  balance: number
  frozen_balance: number
  concurrency: number
  rpm_limit: number
  allowed_groups: number[]
  restrict_public_groups: boolean
  last_login_at?: string | null
  last_active_at?: string | null
  created_at: string
  updated_at: string
  usage: SubAccountUsageStats
}

export interface SubAccountListSummary {
  period: string
  total_count: number
  active_count: number
  disabled_count: number
  parent_balance: number
  total_child_balance: number
  total_requests: number
  total_tokens: number
  total_cost: number
  total_actual_cost: number
  total_active_api_keys: number
}

export interface SubAccountListResult {
  summary: SubAccountListSummary
  items: SubAccountItem[]
}

export interface SubAccountTransferResult {
  direction: 'to_child' | 'from_child'
  parent_user_id: number
  child_user_id: number
  amount: number
  parent_balance: number
  child_balance: number
  notes?: string
}

export interface CreateSubAccountRequest {
  email: string
  password: string
  username?: string
  notes?: string
  concurrency?: number
  rpm_limit?: number
  allowed_groups?: number[]
  initial_balance?: number
}

export interface CreateSubAccountResponse {
  sub_account: SubAccountItem
  transfer: SubAccountTransferResult | null
}

export interface UpdateSubAccountRequest {
  username?: string
  notes?: string
  concurrency?: number
  rpm_limit?: number
  allowed_groups?: number[]
}

export interface TransferSubAccountRequest {
  amount: number
  notes?: string
}

export interface ReclaimSubAccountRequest {
  amount?: number
  reclaim_all?: boolean
  notes?: string
}

export async function list(period: SubAccountPeriod = 'month'): Promise<SubAccountListResult> {
  const { data } = await apiClient.get<SubAccountListResult>('/sub-accounts', {
    params: { period }
  })
  return data
}

export async function summary(period: SubAccountPeriod = 'month'): Promise<SubAccountListSummary> {
  const { data } = await apiClient.get<SubAccountListSummary>('/sub-accounts/summary', {
    params: { period }
  })
  return data
}

export async function getById(id: number, period: SubAccountPeriod = 'month'): Promise<SubAccountItem> {
  const { data } = await apiClient.get<SubAccountItem>(`/sub-accounts/${id}`, {
    params: { period }
  })
  return data
}

export async function create(payload: CreateSubAccountRequest): Promise<CreateSubAccountResponse> {
  const { data } = await apiClient.post<CreateSubAccountResponse>('/sub-accounts', payload)
  return data
}

export async function update(id: number, payload: UpdateSubAccountRequest): Promise<SubAccountItem> {
  const { data } = await apiClient.put<SubAccountItem>(`/sub-accounts/${id}`, payload)
  return data
}

export async function updateStatus(
  id: number,
  status: 'active' | 'disabled'
): Promise<SubAccountItem> {
  const { data } = await apiClient.put<SubAccountItem>(`/sub-accounts/${id}/status`, { status })
  return data
}

export async function resetPassword(id: number, password: string): Promise<{ message: string }> {
  const { data } = await apiClient.post<{ message: string }>(
    `/sub-accounts/${id}/reset-password`,
    { password }
  )
  return data
}

export async function transfer(
  id: number,
  payload: TransferSubAccountRequest
): Promise<SubAccountTransferResult> {
  const { data } = await apiClient.post<SubAccountTransferResult>(
    `/sub-accounts/${id}/transfer`,
    payload
  )
  return data
}

export async function reclaim(
  id: number,
  payload: ReclaimSubAccountRequest
): Promise<SubAccountTransferResult> {
  const { data } = await apiClient.post<SubAccountTransferResult>(
    `/sub-accounts/${id}/reclaim`,
    payload
  )
  return data
}

export const subAccountsAPI = {
  list,
  summary,
  getById,
  create,
  update,
  updateStatus,
  resetPassword,
  transfer,
  reclaim
}

export default subAccountsAPI

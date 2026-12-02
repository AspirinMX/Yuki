import { adminRequest, requestJson } from '@/lib/api/client';
import type {
  AdminOverview,
  AgentRun,
  AssistantTemplate,
  AssistantTemplateInput,
  AuditEvent,
  CreateInviteCodesPayload,
  CreateModelPayload,
  CreateProviderPayload,
  InviteCode,
  InviteRedemption,
  ProviderCategory,
  ProviderItem,
  ProviderModel,
  ProviderModelType,
  RiskPolicy,
  RiskPolicySpec,
  RunTrace,
  SystemSettingsMap,
  TestProviderResult,
  ToolCallRecord,
  UpdateInviteCodePayload,
  UpdateModelPayload,
  UpdateProviderPayload,
  User,
  UserRole,
  UserStatus,
} from '@/lib/types/admin';

export const authApi = {
  login: (identifier: string, password: string) =>
    requestJson<{ user: User }>('/api/auth/login', {
      method: 'POST',
      body: { identifier, password },
      redirectOnUnauthorized: false,
    }),

  logout: () =>
    requestJson<{ ok: boolean }>('/api/auth/logout', {
      method: 'POST',
      redirectOnUnauthorized: false,
    }),

  me: () =>
    requestJson<{ user: User }>('/api/auth/me', {
      redirectOnUnauthorized: false,
    }),
};

export const adminApi = {
  getOverview: () => adminRequest<AdminOverview>('/admin/overview'),

  listUsers: (params?: { q?: string; limit?: number; offset?: number }) =>
    adminRequest<{ items: User[]; total: number }>('/admin/users', { query: params }),

  updateUser: (id: string, payload: { role?: UserRole; status?: UserStatus }) =>
    adminRequest<User>(`/admin/users/${id}`, { method: 'PATCH', body: payload }),

  listInvites: (params?: { limit?: number; offset?: number }) =>
    adminRequest<{ items: InviteCode[] }>('/admin/invite-codes', { query: params }),

  createInvites: (payload: CreateInviteCodesPayload) =>
    adminRequest<{ items: InviteCode[] }>('/admin/invite-codes', {
      method: 'POST',
      body: payload,
    }),

  getInvite: (id: string) =>
    adminRequest<{ invite_code: InviteCode; redemptions: InviteRedemption[] }>(
      `/admin/invite-codes/${id}`,
    ),

  updateInvite: (id: string, payload: UpdateInviteCodePayload) =>
    adminRequest<InviteCode>(`/admin/invite-codes/${id}`, {
      method: 'PATCH',
      body: payload,
    }),

  deleteInvite: (id: string) =>
    adminRequest<void>(`/admin/invite-codes/${id}`, { method: 'DELETE' }),

  listTemplates: () =>
    adminRequest<{ items: AssistantTemplate[] }>('/admin/assistant-templates'),

  createTemplate: (payload: AssistantTemplateInput) =>
    adminRequest<AssistantTemplate>('/admin/assistant-templates', {
      method: 'POST',
      body: payload,
    }),

  updateTemplate: (id: string, payload: AssistantTemplateInput) =>
    adminRequest<AssistantTemplate>(`/admin/assistant-templates/${id}`, {
      method: 'PATCH',
      body: payload,
    }),

  deleteTemplate: (id: string) =>
    adminRequest<void>(`/admin/assistant-templates/${id}`, { method: 'DELETE' }),

  listRuns: (params?: { status?: string; min_steps?: number; limit?: number; offset?: number }) =>
    adminRequest<{ items: AgentRun[] }>('/admin/runs', { query: params }),

  getRunTrace: (id: string) => adminRequest<RunTrace>(`/admin/runs/${id}/trace`),

  listToolCalls: (params?: { review_decision?: string; limit?: number; offset?: number }) =>
    adminRequest<{ items: ToolCallRecord[] }>('/admin/tool-calls', { query: params }),

  listRiskPolicies: (params?: { limit?: number }) =>
    adminRequest<{ active: RiskPolicy | null; versions: RiskPolicy[] }>('/admin/risk-policies', {
      query: params,
    }),

  dispatchRiskPolicy: (payload: { note: string; spec: RiskPolicySpec }) =>
    adminRequest<{ policy: RiskPolicy }>('/admin/risk-policies/dispatch', {
      method: 'POST',
      body: payload,
    }),

  listAuditLogs: (params?: {
    actor_id?: string;
    action?: string;
    severity?: string;
    outcome?: string;
    from?: string;
    to?: string;
    limit?: number;
    offset?: number;
  }) => adminRequest<{ items: AuditEvent[] }>('/admin/audit-logs', { query: params }),

  getSettings: () => adminRequest<{ settings: SystemSettingsMap }>('/admin/settings'),

  updateSettings: (payload: SystemSettingsMap) =>
    adminRequest<{ settings: SystemSettingsMap }>('/admin/settings', {
      method: 'PATCH',
      body: payload,
    }),

  listProviders: (params?: { category?: ProviderCategory }) =>
    adminRequest<{ items: ProviderItem[] }>('/admin/providers', { query: params }),

  createProvider: (payload: CreateProviderPayload) =>
    adminRequest<ProviderItem>('/admin/providers', {
      method: 'POST',
      body: payload,
    }),

  updateProvider: (id: string, payload: UpdateProviderPayload) =>
    adminRequest<ProviderItem>(`/admin/providers/${id}`, {
      method: 'PATCH',
      body: payload,
    }),

  deleteProvider: (id: string) =>
    adminRequest<void>(`/admin/providers/${id}`, { method: 'DELETE' }),

  testProvider: (id: string) =>
    adminRequest<TestProviderResult>(`/admin/providers/${id}/test`, {
      method: 'POST',
    }),

  listModels: (params?: { provider_id?: string; model_type?: ProviderModelType }) =>
    adminRequest<{ items: ProviderModel[] }>('/admin/models', { query: params }),

  createModel: (payload: CreateModelPayload) =>
    adminRequest<ProviderModel>('/admin/models', {
      method: 'POST',
      body: payload,
    }),

  updateModel: (id: string, payload: UpdateModelPayload) =>
    adminRequest<ProviderModel>(`/admin/models/${id}`, {
      method: 'PATCH',
      body: payload,
    }),

  deleteModel: (id: string) =>
    adminRequest<void>(`/admin/models/${id}`, { method: 'DELETE' }),
};

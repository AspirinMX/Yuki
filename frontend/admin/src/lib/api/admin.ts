import { adminRequest, changeSession, requestJson } from '@/lib/api/client';
import type {
  AdminAccount,
  AdminDesktop,
  AdminOverview,
  AdminRole,
  AdminSessionItem,
  AdminWebhook,
  AgentRun,
  AssistantTemplate,
  AssistantTemplateInput,
  AuditEvent,
  CreateModelPayload,
  CreateProviderPayload,
  CreditAccount,
  CreditLedgerEntry,
  CreditPrice,
  CreditPriceBook,
  CreditPriceInput,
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
  TOTPSetupResult,
  UpdateModelPayload,
  UpdateProviderPayload,
  User,
  UserStatus,
} from '@/lib/types/admin';

export const authApi = {
  login: (identifier: string, password: string) =>
    changeSession<{ user: AdminAccount; mfa_required?: boolean; mfa_token?: string }>(
      '/api/auth/login',
      { identifier, password },
    ),

  verifyMfa: (mfaToken: string, code: string) =>
    changeSession<{ user: AdminAccount }>('/api/auth/mfa', { mfa_token: mfaToken, code }),

  logout: () =>
    changeSession<{ ok: boolean }>('/api/auth/logout'),

  me: () =>
    requestJson<{ user: AdminAccount }>('/api/auth/me', {
      redirectOnUnauthorized: false,
    }),
};

export const adminApi = {
  getOverview: () => adminRequest<AdminOverview>('/admin/overview'),

  listDesktops: (params?: { limit?: number; offset?: number }) =>
    adminRequest<{ items: AdminDesktop[]; total: number }>('/admin/desktops', {
      query: params,
    }),

  listWebhooks: (params?: { q?: string; status?: string; limit?: number; offset?: number }) =>
    adminRequest<{ items: AdminWebhook[]; total: number }>('/admin/webhooks', {
      query: params,
    }),

  updateWebhook: (id: string, payload: { disabled_by_admin: boolean }) =>
    adminRequest<AdminWebhook>(`/admin/webhooks/${id}`, {
      method: 'PATCH',
      body: payload,
    }),

  deleteWebhook: (id: string) =>
    adminRequest<void>(`/admin/webhooks/${id}`, { method: 'DELETE' }),

  listUsers: (params?: { q?: string; limit?: number; offset?: number }) =>
    adminRequest<{ items: User[]; total: number }>('/admin/users', { query: params }),

  updateUser: (id: string, payload: { status: UserStatus }) =>
    adminRequest<User>(`/admin/users/${id}`, { method: 'PATCH', body: payload }),

  listAdmins: (params?: { q?: string; limit?: number; offset?: number }) =>
    adminRequest<{ items: AdminAccount[]; total: number }>('/admin/admins', { query: params }),

  createAdmin: (payload: {
    email: string;
    username: string;
    password: string;
    display_name?: string;
    role: AdminRole;
  }) => adminRequest<AdminAccount>('/admin/admins', { method: 'POST', body: payload }),

  updateAdmin: (
    id: string,
    payload: { display_name?: string; role?: AdminRole; status?: UserStatus },
  ) => adminRequest<AdminAccount>(`/admin/admins/${id}`, { method: 'PATCH', body: payload }),

  changeMyPassword: (currentPassword: string, newPassword: string) =>
    adminRequest<void>('/admin/me/password', {
      method: 'POST',
      body: { current_password: currentPassword, new_password: newPassword },
    }),

  setupMyTotp: () => adminRequest<TOTPSetupResult>('/admin/me/totp/setup', { method: 'POST' }),

  enableMyTotp: (code: string) =>
    adminRequest<{ recovery_codes: string[] }>('/admin/me/totp/enable', {
      method: 'POST',
      body: { code },
    }),

  disableMyTotp: (password: string, code: string) =>
    adminRequest<void>('/admin/me/totp/disable', {
      method: 'POST',
      body: { password, code },
    }),

  listMySessions: () => adminRequest<{ items: AdminSessionItem[] }>('/admin/me/sessions'),

  revokeMySession: (sessionId: string) =>
    adminRequest<void>(`/admin/me/sessions/${sessionId}`, { method: 'DELETE' }),

  listCreditAccounts: (params?: { q?: string; limit?: number; offset?: number }) =>
    adminRequest<{ items: CreditAccount[]; total: number }>('/admin/credits/accounts', {
      query: params,
    }),

  adjustCredit: (
    userId: string,
    payload: {
      delta_usd_micros?: number;
      delta_usd?: number | string;
      reason: string;
      request_id: string;
      kind?: 'grant' | 'adjustment' | 'reversal';
      allow_negative?: boolean;
      reverses_entry_id?: number;
    },
  ) =>
    adminRequest<{ entry: CreditLedgerEntry; account: CreditAccount }>(
      '/admin/credits/accounts/' + userId + '/entries',
      { method: 'POST', body: payload },
    ),

  listCreditLedger: (userId: string, params?: { limit?: number; offset?: number }) =>
    adminRequest<{ items: CreditLedgerEntry[] }>('/admin/credits/accounts/' + userId + '/ledger', {
      query: params,
    }),

  listPriceBooks: () =>
    adminRequest<{
      items: CreditPriceBook[];
      active?: CreditPriceBook;
      active_prices?: CreditPrice[];
    }>('/admin/credits/price-books'),

  getPriceBook: (id: string) =>
    adminRequest<{ book: CreditPriceBook; prices: CreditPrice[] }>(
      `/admin/credits/price-books/${id}`,
    ),

  createPriceBook: (payload: {
    version?: number;
    publish?: boolean;
    prices: CreditPriceInput[];
  }) =>
    adminRequest<{ book: CreditPriceBook; prices: CreditPrice[] }>('/admin/credits/price-books', {
      method: 'POST',
      body: payload,
    }),

  publishPriceBook: (id: string) =>
    adminRequest<{ book: CreditPriceBook; prices: CreditPrice[] }>(
      `/admin/credits/price-books/${id}/publish`,
      { method: 'POST' },
    ),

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

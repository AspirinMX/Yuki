import * as Device from 'expo-device';
import { Platform } from 'react-native';
import {
  apiRequest,
  getOrCreateDeviceId,
} from '@/lib/api/client';
import { uploadMedia } from '@/lib/api/media-upload';
import type {
  Assistant,
  AssistantDelta,
  DesktopSandbox,
  DesktopStartResult,
  AssistantSchedule,
  AssistantTemplate,
  AuthTokens,
  BootstrapPayload,
  CreditAccount,
  InterestTopic,
  MCPServer,
  MediaDownloadURLs,
  Message,
  MessagePart,
  ModelConfig,
  ToolConfig,
  ToolSpec,
  User,
  UserSettings,
  CoreMemoryTree,
} from '@/lib/types/api';

function getPlatformName(): string {
  if (Platform.OS === 'ios') return 'ios';
  if (Platform.OS === 'android') return 'android';
  return 'web';
}

export const yukiApi = {
  async login(identifier: string, password: string): Promise<AuthTokens> {
    const deviceId = await getOrCreateDeviceId();
    return apiRequest<AuthTokens>('/auth/login', {
      method: 'POST',
      auth: false,
      body: {
        identifier,
        password,
        device_id: deviceId,
        device_name: Device.modelName ?? 'Yuki App',
        platform: getPlatformName(),
      },
    });
  },

  async register(input: {
    email: string;
    username: string;
    display_name?: string;
    password: string;
  }): Promise<AuthTokens> {
    const deviceId = await getOrCreateDeviceId();
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai';
    return apiRequest<AuthTokens>('/auth/register', {
      method: 'POST',
      auth: false,
      body: {
        ...input,
        device_id: deviceId,
        device_name: Device.modelName ?? 'Yuki App',
        platform: getPlatformName(),
        timezone: tz,
      },
    });
  },

  logout: () => apiRequest<void>('/auth/logout', { method: 'POST' }),

  getLocalDbKey: () => apiRequest<{ local_db_key: string }>('/auth/local-key'),

  issueWsTicket: () =>
    apiRequest<{ ticket: string; expires_at: string }>('/auth/ws-ticket', { method: 'POST' }),

  getMe: () => apiRequest<User>('/me'),

  getCreditAccount: () => apiRequest<CreditAccount>('/credits/account'),

  updateMe: (payload: { display_name?: string; settings?: UserSettings }) =>
    apiRequest<User>('/me', { method: 'PATCH', body: payload }),

  listInterests: () => apiRequest<{ items: InterestTopic[] }>('/interests'),

  async upsertPushToken(pushToken: string): Promise<void> {
    const deviceId = await getOrCreateDeviceId();
    await apiRequest<void>(`/devices/${encodeURIComponent(deviceId)}/push-token`, {
      method: 'PUT',
      body: { push_token: pushToken },
    });
  },

  syncBootstrap: () => apiRequest<BootstrapPayload>('/sync/bootstrap'),

  syncDelta: (cursors: Record<string, number>) => {
    const cursorStr = Object.entries(cursors)
      .map(([aid, seq]) => `${aid}:${seq}`)
      .join(',');
    return apiRequest<{ deltas: AssistantDelta[] }>('/sync/delta', {
      query: { cursors: cursorStr, limit: 100 },
    });
  },

  listTemplates: () => apiRequest<{ items: AssistantTemplate[] }>('/assistant-templates'),

  listAssistants: (includeArchived = false) =>
    apiRequest<{ items: Assistant[] }>('/assistants', {
      query: includeArchived ? { include_archived: true } : undefined,
    }),

  getAssistant: (id: string) => apiRequest<Assistant>(`/assistants/${id}`),

  createAssistant: (payload: {
    template_id?: string;
    name?: string;
    bio?: string;
    system_prompt?: string;
    model_config?: Partial<ModelConfig>;
    tool_config?: Partial<ToolConfig>;
    pinned?: boolean;
  }) => apiRequest<Assistant>('/assistants', { method: 'POST', body: payload }),

  updateAssistant: (
    id: string,
    payload: {
      name?: string;
      bio?: string;
      system_prompt?: string;
      avatar_asset_id?: string | null;
      model_config?: Partial<ModelConfig>;
      tool_config?: Partial<ToolConfig>;
      pinned?: boolean;
      archived?: boolean;
    },
  ) => apiRequest<Assistant>(`/assistants/${id}`, { method: 'PATCH', body: payload }),

  deleteAssistant: (id: string) => apiRequest<void>(`/assistants/${id}`, { method: 'DELETE' }),

  getDesktop: (assistantId: string) =>
    apiRequest<DesktopSandbox>(`/assistants/${assistantId}/desktop`),

  startDesktop: (assistantId: string) =>
    apiRequest<DesktopStartResult>(`/assistants/${assistantId}/desktop/start`, {
      method: 'POST',
    }),

  pauseDesktop: (assistantId: string) =>
    apiRequest<DesktopSandbox>(`/assistants/${assistantId}/desktop/pause`, {
      method: 'POST',
    }),

  listMessages: (id: string, params?: { before_seq?: number; after_seq?: number; limit?: number }) =>
    apiRequest<{ items: Message[] }>(`/assistants/${id}/messages`, { query: params }),

  sendMessage: (
    id: string,
    payload: {
      client_msg_id: string;
      content_text: string;
      parts?: MessagePart[];
      reply_to_seq?: number;
    },
  ) => apiRequest<Message>(`/assistants/${id}/messages`, { method: 'POST', body: payload }),

  markRead: (id: string, lastReadSeq: number) =>
    apiRequest<{ last_read_seq: number; unread_count: number }>(`/assistants/${id}/read`, {
      method: 'POST',
      body: { last_read_seq: lastReadSeq },
    }),

  cancelRun: (runId: string) => apiRequest<void>(`/runs/${runId}/cancel`, { method: 'POST' }),

  // 定时任务
  listAllSchedules: () =>
    apiRequest<{ items: AssistantSchedule[] }>('/schedules'),

  listSchedules: (assistantId: string) =>
    apiRequest<{ items: AssistantSchedule[] }>(`/assistants/${assistantId}/schedules`),

  createSchedule: (
    assistantId: string,
    payload: {
      name: string;
      schedule_type: 'cron' | 'once' | 'interval';
      cron_expr?: string;
      interval_minutes?: number;
      run_at?: string;
      timezone?: string;
      prompt_payload: string;
      enabled?: boolean;
    },
  ) =>
    apiRequest<AssistantSchedule>(`/assistants/${assistantId}/schedules`, {
      method: 'POST',
      body: payload,
    }),

  updateSchedule: (
    scheduleId: string,
    payload: {
      name?: string;
      cron_expr?: string;
      interval_minutes?: number;
      run_at?: string;
      timezone?: string;
      prompt_payload?: string;
      enabled?: boolean;
    },
  ) => apiRequest<AssistantSchedule>(`/schedules/${scheduleId}`, { method: 'PATCH', body: payload }),

  deleteSchedule: (scheduleId: string) =>
    apiRequest<void>(`/schedules/${scheduleId}`, { method: 'DELETE' }),

  // 助手记忆（仅保留轻列表查看与删除）
  getCoreMemory: (assistantId: string) =>
    apiRequest<CoreMemoryTree>(`/assistants/${assistantId}/core-memory`),

  deleteCoreMemoryEntry: (assistantId: string, entryId: string) =>
    apiRequest<void>(`/assistants/${assistantId}/core-memory/entries/${entryId}`, {
      method: 'DELETE',
    }),

  // 媒体上传与展示地址
  uploadMedia,

  getMediaUrl: (assetId: string) => apiRequest<MediaDownloadURLs>(`/media/${assetId}/url`),

  // 自定义 MCP 与扩展能力
  listTools: () => apiRequest<{ items: ToolSpec[] }>('/tools'),

  listMCPServers: () => apiRequest<{ items: MCPServer[] }>('/mcp-servers'),

  createMCPServer: (payload: {
    name: string;
    transport?: 'http';
    endpoint_or_cmd: string;
    headers?: Record<string, string>;
    enabled?: boolean;
  }) => apiRequest<MCPServer>('/mcp-servers', { method: 'POST', body: payload }),

  updateMCPServer: (
    id: string,
    payload: {
      name?: string;
      endpoint_or_cmd?: string;
      headers?: Record<string, string>;
      enabled?: boolean;
    },
  ) => apiRequest<MCPServer>(`/mcp-servers/${id}`, { method: 'PATCH', body: payload }),

  deleteMCPServer: (id: string) => apiRequest<void>(`/mcp-servers/${id}`, { method: 'DELETE' }),
};

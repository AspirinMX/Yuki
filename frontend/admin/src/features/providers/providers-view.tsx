'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Badge,
  Button,
  Card,
  Checkbox,
  Drawer,
  Empty,
  Form,
  Grid,
  Input,
  InputNumber,
  Message,
  Modal,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import {
  IconDelete,
  IconEdit,
  IconPlus,
  IconRefresh,
  IconThunderbolt,
} from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatDateTime,
  formatNumber,
  MODEL_TYPE_META,
  MODEL_TYPE_OPTIONS,
  PROVIDER_DRIVER_LABEL,
  REASONING_EFFORT_LABEL,
  REASONING_EFFORT_OPTIONS,
} from '@/lib/formatters/labels';
import type {
  ProviderCategory,
  ProviderItem,
  ProviderModel,
  ProviderModelType,
  ReasoningEffort,
} from '@/lib/types/admin';

const { Row, Col } = Grid;

interface ProviderFormValues {
  name: string;
  base_url: string;
  api_key: string;
  clear_api_key: boolean;
  timeout_seconds: number;
  cache_ttl_seconds: number;
  is_default: boolean;
  enabled: boolean;
}

interface ModelFormValues {
  provider_id: string;
  model_id: string;
  display_name: string;
  model_type: ProviderModelType;
  max_input_tokens: number;
  max_output_tokens: number;
  embedding_dimensions: number;
  supports_reasoning: boolean;
  supports_vision: boolean;
  default_reasoning_effort: ReasoningEffort;
  is_default: boolean;
  enabled: boolean;
  sort_order: number;
}

function translateProbeError(message: string): string {
  const lower = message.toLowerCase();
  if (lower.includes('api key is not configured')) {
    return '请先配置 API 密钥后再测试连接';
  }
  if (lower.includes('authentication failed') || lower.includes('401') || lower.includes('403')) {
    return 'API 密钥鉴权失败，请检查密钥是否有效';
  }
  if (lower.includes('timeout') || lower.includes('deadline exceeded')) {
    return '连接上游服务超时，请检查接口地址与网络连通性';
  }
  if (lower.includes('no such host') || lower.includes('connection refused')) {
    return '无法访问目标接口地址，请检查域名与端口';
  }
  return '连接测试未通过，请检查接口地址与密钥是否正确';
}

export function ProvidersView() {
  const [activeTab, setActiveTab] = useState<'llm' | 'models' | 'search'>('llm');
  const [providers, setProviders] = useState<ProviderItem[]>([]);
  const [models, setModels] = useState<ProviderModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);
  const [testingId, setTestingId] = useState<string | null>(null);

  // Model list filters
  const [filterProviderId, setFilterProviderId] = useState<string | undefined>(undefined);
  const [filterModelType, setFilterModelType] = useState<ProviderModelType | undefined>(undefined);

  // Provider drawer state
  const [providerDrawerOpen, setProviderDrawerOpen] = useState(false);
  const [providerDrawerCategory, setProviderDrawerCategory] = useState<ProviderCategory>('llm');
  const [editingProvider, setEditingProvider] = useState<ProviderItem | null>(null);
  const [savingProvider, setSavingProvider] = useState(false);
  const [providerForm] = Form.useForm<ProviderFormValues>();

  // Model drawer state
  const [modelDrawerOpen, setModelDrawerOpen] = useState(false);
  const [editingModel, setEditingModel] = useState<ProviderModel | null>(null);
  const [savingModel, setSavingModel] = useState(false);
  const [selectedModelType, setSelectedModelType] = useState<ProviderModelType>('chat');
  const [modelForm] = Form.useForm<ModelFormValues>();

  useEffect(() => {
    let active = true;
    Promise.all([adminApi.listProviders(), adminApi.listModels()])
      .then(([provRes, modelRes]) => {
        if (!active) return;
        setProviders(provRes.items ?? []);
        setModels(modelRes.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载服务商与模型列表失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const llmProviders = useMemo(
    () => providers.filter((p) => p.category === 'llm'),
    [providers],
  );
  const searchProviders = useMemo(
    () => providers.filter((p) => p.category === 'search'),
    [providers],
  );

  const filteredModels = useMemo(() => {
    return models.filter((m) => {
      if (filterProviderId && m.provider_id !== filterProviderId) return false;
      if (filterModelType && m.model_type !== filterModelType) return false;
      return true;
    });
  }, [models, filterProviderId, filterModelType]);

  // --- Provider actions ---

  const openCreateProvider = (category: ProviderCategory) => {
    setProviderDrawerCategory(category);
    setEditingProvider(null);
    providerForm.resetFields();
    providerForm.setFieldsValue({
      name: '',
      base_url: category === 'llm' ? 'https://api.openai.com/v1' : 'https://api.tavily.com',
      api_key: '',
      clear_api_key: false,
      timeout_seconds: category === 'llm' ? 600 : 30,
      cache_ttl_seconds: 600,
      is_default: (category === 'llm' ? llmProviders.length : searchProviders.length) === 0,
      enabled: true,
    });
    setProviderDrawerOpen(true);
  };

  const openEditProvider = (item: ProviderItem) => {
    setProviderDrawerCategory(item.category);
    setEditingProvider(item);
    providerForm.resetFields();
    providerForm.setFieldsValue({
      name: item.name,
      base_url: item.base_url,
      api_key: '',
      clear_api_key: false,
      timeout_seconds: item.extra_config?.timeout_seconds ?? (item.category === 'llm' ? 600 : 30),
      cache_ttl_seconds: item.extra_config?.cache_ttl_seconds ?? 600,
      is_default: item.is_default,
      enabled: item.enabled,
    });
    setProviderDrawerOpen(true);
  };

  const handleSaveProvider = async () => {
    let values: ProviderFormValues;
    try {
      values = await providerForm.validate();
    } catch {
      return;
    }
    const newKey = values.api_key?.trim();
    if (newKey && values.clear_api_key) {
      Message.warning('请勿同时填写新密钥并勾选清除已保存密钥');
      return;
    }
    setSavingProvider(true);
    try {
      const extra =
        providerDrawerCategory === 'search'
          ? {
              timeout_seconds: values.timeout_seconds,
              cache_ttl_seconds: values.cache_ttl_seconds,
            }
          : { timeout_seconds: values.timeout_seconds };

      if (editingProvider) {
        await adminApi.updateProvider(editingProvider.id, {
          name: values.name.trim(),
          base_url: values.base_url.trim(),
          api_key: values.api_key?.trim() ? values.api_key.trim() : undefined,
          clear_api_key: Boolean(values.clear_api_key),
          extra_config: extra,
          is_default: values.is_default,
          enabled: values.enabled,
        });
        Message.success('服务商配置已更新');
      } else {
        await adminApi.createProvider({
          name: values.name.trim(),
          category: providerDrawerCategory,
          driver: providerDrawerCategory === 'llm' ? 'openai_responses' : 'tavily',
          base_url: values.base_url.trim(),
          api_key: values.api_key?.trim() || undefined,
          extra_config: extra,
          is_default: values.is_default,
          enabled: values.enabled,
        });
        Message.success('服务商已添加');
      }
      setProviderDrawerOpen(false);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '保存服务商失败');
    } finally {
      setSavingProvider(false);
    }
  };

  const handleToggleProviderEnabled = async (item: ProviderItem, enabled: boolean) => {
    const execute = async () => {
      try {
        await adminApi.updateProvider(item.id, { enabled });
        Message.success(enabled ? `已启用「${item.name}」` : `已停用「${item.name}」`);
        triggerReload();
      } catch (err) {
        Message.error(err instanceof ApiError ? err.message : '更新状态失败');
        throw err;
      }
    };
    if (!enabled) {
      Modal.confirm({
        title: `停用服务商 · ${item.name}`,
        content:
          item.category === 'llm'
            ? '停用后依赖该服务商的线上对话与后台任务将立即受影响，可随时重新启用。'
            : '停用后依赖该联网搜索服务的助手将无法获取实时网页内容，可随时重新启用。',
        okText: '确认停用',
        cancelText: '取消',
        okButtonProps: { status: 'danger' },
        onOk: execute,
      });
      return;
    }
    await execute().catch(() => undefined);
  };

  const handleTestProvider = async (item: ProviderItem) => {
    setTestingId(item.id);
    try {
      const res = await adminApi.testProvider(item.id);
      if (res.ok) {
        const extra =
          item.category === 'llm' && typeof res.models_found === 'number' && res.models_found > 0
            ? `，发现 ${res.models_found} 个可用模型`
            : '';
        Message.success(`连接正常（耗时 ${res.latency_ms} 毫秒${extra}）`);
      } else {
        Message.error(translateProbeError(res.message));
      }
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '连接测试失败');
    } finally {
      setTestingId(null);
    }
  };

  const handleDeleteProvider = (item: ProviderItem) => {
    const isLLM = item.category === 'llm';
    Modal.confirm({
      title: `删除服务商 · ${item.name}`,
      content: isLLM
        ? '删除后将同时移除该服务商下挂载的全部模型配置，正在依赖该服务商的对话将受到影响，且操作不可恢复。'
        : '删除后该联网搜索服务将立即失效，依赖联网检索的助手将无法获取实时网页内容，且操作不可恢复。',
      okText: '确认删除',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        try {
          await adminApi.deleteProvider(item.id);
          Message.success(`已删除「${item.name}」`);
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '删除服务商失败');
          throw err;
        }
      },
    });
  };

  // --- Model actions ---

  const openCreateModel = (presetProviderId?: string) => {
    const defaultProvId =
      presetProviderId ??
      llmProviders.find((p) => p.is_default)?.id ??
      llmProviders[0]?.id ??
      '';
    setEditingModel(null);
    setSelectedModelType('chat');
    modelForm.resetFields();
    modelForm.setFieldsValue({
      provider_id: defaultProvId,
      model_id: '',
      display_name: '',
      model_type: 'chat',
      max_input_tokens: 1000000,
      max_output_tokens: 128000,
      embedding_dimensions: 512,
      supports_reasoning: true,
      supports_vision: true,
      default_reasoning_effort: 'medium',
      is_default: false,
      enabled: true,
      sort_order: 50,
    });
    setModelDrawerOpen(true);
  };

  const openEditModel = (item: ProviderModel) => {
    setEditingModel(item);
    setSelectedModelType(item.model_type);
    modelForm.resetFields();
    modelForm.setFieldsValue({
      provider_id: item.provider_id,
      model_id: item.model_id,
      display_name: item.display_name,
      model_type: item.model_type,
      max_input_tokens: item.max_input_tokens,
      max_output_tokens: item.max_output_tokens,
      embedding_dimensions: item.embedding_dimensions || 512,
      supports_reasoning: item.supports_reasoning,
      supports_vision: item.supports_vision,
      default_reasoning_effort: item.default_reasoning_effort,
      is_default: item.is_default,
      enabled: item.enabled,
      sort_order: item.sort_order,
    });
    setModelDrawerOpen(true);
  };

  const handleSaveModel = async () => {
    let values: ModelFormValues;
    try {
      values = await modelForm.validate();
    } catch {
      return;
    }
    setSavingModel(true);
    try {
      const isEmbed = values.model_type === 'embedding';
      const payload = {
        provider_id: values.provider_id,
        model_id: values.model_id.trim(),
        display_name: values.display_name.trim() || values.model_id.trim(),
        model_type: values.model_type,
        max_input_tokens: values.max_input_tokens,
        max_output_tokens: isEmbed ? 0 : values.max_output_tokens,
        embedding_dimensions: isEmbed ? values.embedding_dimensions : 0,
        supports_reasoning: isEmbed ? false : values.supports_reasoning,
        supports_vision: isEmbed ? false : values.supports_vision,
        default_reasoning_effort: isEmbed ? ('none' as ReasoningEffort) : values.default_reasoning_effort,
        is_default: values.is_default,
        enabled: values.enabled,
        sort_order: values.sort_order ?? 0,
      };
      if (editingModel) {
        await adminApi.updateModel(editingModel.id, payload);
        Message.success('模型配置已更新');
      } else {
        await adminApi.createModel(payload);
        Message.success('模型已添加');
      }
      setModelDrawerOpen(false);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '保存模型失败');
    } finally {
      setSavingModel(false);
    }
  };

  const handleToggleModelEnabled = async (item: ProviderModel, enabled: boolean) => {
    const execute = async () => {
      try {
        await adminApi.updateModel(item.id, { enabled });
        Message.success(enabled ? `已启用「${item.display_name}」` : `已停用「${item.display_name}」`);
        triggerReload();
      } catch (err) {
        Message.error(err instanceof ApiError ? err.message : '更新模型状态失败');
        throw err;
      }
    };
    if (!enabled) {
      Modal.confirm({
        title: `停用模型 · ${item.display_name}`,
        content: '停用后新对话与模板配置将不再使用该模型，可随时重新启用。',
        okText: '确认停用',
        cancelText: '取消',
        okButtonProps: { status: 'danger' },
        onOk: execute,
      });
      return;
    }
    await execute().catch(() => undefined);
  };

  const handleDeleteModel = (item: ProviderModel) => {
    Modal.confirm({
      title: `删除模型 · ${item.display_name}`,
      content: '删除后该模型将从可用模型列表中移除，且操作不可恢复。',
      okText: '确认删除',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        try {
          await adminApi.deleteModel(item.id);
          Message.success(`已删除「${item.display_name}」`);
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '删除模型失败');
          throw err;
        }
      },
    });
  };

  // --- Columns ---

  const llmColumns: TableColumnProps<ProviderItem>[] = [
    {
      title: '服务商名称',
      dataIndex: 'name',
      width: 210,
      render: (_, record) => (
        <Space size={6}>
          <span className="font-medium">{record.name}</span>
          {record.is_default && (
            <Tag size="small" color="arcoblue">
              默认
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: '接入协议',
      dataIndex: 'driver',
      width: 150,
      render: (val: string) => PROVIDER_DRIVER_LABEL[val] ?? '其他接入协议',
    },
    {
      title: '接口地址',
      dataIndex: 'base_url',
      ellipsis: true,
    },
    {
      title: '密钥状态',
      width: 190,
      render: (_, record) =>
        record.has_api_key ? (
          <Space size={6}>
            <Badge status="success" text="已配置" />
            {record.api_key_hint && (
              <Tag size="small" color="gray">
                {record.api_key_hint}
              </Tag>
            )}
          </Space>
        ) : (
          <Badge status="warning" text="未配置" />
        ),
    },
    {
      title: '模型数',
      width: 90,
      render: (_, record) => `${record.models?.length ?? 0} 个`,
    },
    {
      title: '启用',
      width: 85,
      render: (_, record) => (
        <Switch
          size="small"
          checked={record.enabled}
          onChange={(val) => void handleToggleProviderEnabled(record, val)}
        />
      ),
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 170,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '操作',
      width: 230,
      fixed: 'right',
      render: (_, record) => (
        <Space size={4}>
          <Button
            type="text"
            size="small"
            icon={<IconThunderbolt />}
            loading={testingId === record.id}
            onClick={() => void handleTestProvider(record)}
          >
            测试
          </Button>
          <Button
            type="text"
            size="small"
            icon={<IconEdit />}
            onClick={() => openEditProvider(record)}
          >
            编辑
          </Button>
          <Button
            type="text"
            size="small"
            status="danger"
            icon={<IconDelete />}
            onClick={() => handleDeleteProvider(record)}
          >
            删除
          </Button>
        </Space>
      ),
    },
  ];

  const searchColumns: TableColumnProps<ProviderItem>[] = [
    {
      title: '服务名称',
      dataIndex: 'name',
      width: 200,
      render: (_, record) => (
        <Space size={6}>
          <span className="font-medium">{record.name}</span>
          {record.is_default && (
            <Tag size="small" color="arcoblue">
              默认
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: '搜索服务',
      dataIndex: 'driver',
      width: 150,
      render: (val: string) => PROVIDER_DRIVER_LABEL[val] ?? '其他接入协议',
    },
    {
      title: '接口地址',
      dataIndex: 'base_url',
      ellipsis: true,
    },
    {
      title: '密钥状态',
      width: 190,
      render: (_, record) =>
        record.has_api_key ? (
          <Space size={6}>
            <Badge status="success" text="已配置" />
            {record.api_key_hint && (
              <Tag size="small" color="gray">
                {record.api_key_hint}
              </Tag>
            )}
          </Space>
        ) : (
          <Badge status="warning" text="未配置" />
        ),
    },
    {
      title: '结果缓存',
      width: 110,
      render: (_, record) => `${record.extra_config?.cache_ttl_seconds ?? 600} 秒`,
    },
    {
      title: '启用',
      width: 85,
      render: (_, record) => (
        <Switch
          size="small"
          checked={record.enabled}
          onChange={(val) => void handleToggleProviderEnabled(record, val)}
        />
      ),
    },
    {
      title: '操作',
      width: 230,
      fixed: 'right',
      render: (_, record) => (
        <Space size={4}>
          <Button
            type="text"
            size="small"
            icon={<IconThunderbolt />}
            loading={testingId === record.id}
            onClick={() => void handleTestProvider(record)}
          >
            测试
          </Button>
          <Button
            type="text"
            size="small"
            icon={<IconEdit />}
            onClick={() => openEditProvider(record)}
          >
            编辑
          </Button>
          <Button
            type="text"
            size="small"
            status="danger"
            icon={<IconDelete />}
            onClick={() => handleDeleteProvider(record)}
          >
            删除
          </Button>
        </Space>
      ),
    },
  ];

  const modelColumns: TableColumnProps<ProviderModel>[] = [
    {
      title: '模型名称',
      dataIndex: 'display_name',
      width: 220,
      render: (_, record) => (
        <Space size={6}>
          <span className="font-medium">{record.display_name}</span>
          {record.is_default && (
            <Tag size="small" color="arcoblue">
              默认
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: '模型标识',
      dataIndex: 'model_id',
      width: 200,
    },
    {
      title: '所属服务商',
      dataIndex: 'provider_name',
      width: 150,
      render: (val?: string) => val || '—',
    },
    {
      title: '类型',
      dataIndex: 'model_type',
      width: 105,
      render: (val: string) => {
        const meta = MODEL_TYPE_META[val] ?? { label: '其他类型', color: 'gray' };
        return (
          <Tag size="small" color={meta.color}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: '容量 / 维度',
      width: 190,
      render: (_, record) =>
        record.model_type === 'embedding'
          ? `${formatNumber(record.embedding_dimensions)} 维`
          : `输入 ${formatNumber(record.max_input_tokens)} / 输出 ${formatNumber(record.max_output_tokens)}`,
    },
    {
      title: '默认思考深度',
      width: 115,
      render: (_, record) =>
        record.model_type === 'embedding'
          ? '—'
          : REASONING_EFFORT_LABEL[record.default_reasoning_effort] ?? '标准',
    },
    {
      title: '能力',
      width: 130,
      render: (_, record) =>
        record.model_type === 'embedding' ? (
          '—'
        ) : (
          <Space size={4}>
            {record.supports_reasoning && <Tag size="small">深度思考</Tag>}
            {record.supports_vision && <Tag size="small">识图</Tag>}
          </Space>
        ),
    },
    {
      title: '启用',
      width: 80,
      render: (_, record) => (
        <Switch
          size="small"
          checked={record.enabled}
          onChange={(val) => void handleToggleModelEnabled(record, val)}
        />
      ),
    },
    {
      title: '操作',
      width: 140,
      fixed: 'right',
      render: (_, record) => (
        <Space size={4}>
          <Button
            type="text"
            size="small"
            icon={<IconEdit />}
            onClick={() => openEditModel(record)}
          >
            编辑
          </Button>
          <Button
            type="text"
            size="small"
            status="danger"
            icon={<IconDelete />}
            onClick={() => handleDeleteModel(record)}
          >
            删除
          </Button>
        </Space>
      ),
    },
  ];

  const primaryAction = () => {
    if (activeTab === 'llm') {
      return (
        <Button type="primary" icon={<IconPlus />} onClick={() => openCreateProvider('llm')}>
          添加大模型服务商
        </Button>
      );
    }
    if (activeTab === 'models') {
      return (
        <Button
          type="primary"
          icon={<IconPlus />}
          disabled={llmProviders.length === 0}
          onClick={() => openCreateModel(filterProviderId)}
        >
          添加模型
        </Button>
      );
    }
    return (
      <Button type="primary" icon={<IconPlus />} onClick={() => openCreateProvider('search')}>
        添加搜索服务
      </Button>
    );
  };

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">模型与服务商</h1>
        <Space>
          <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
            刷新
          </Button>
          {primaryAction()}
        </Space>
      </div>

      <Card>
        <Tabs
          activeTab={activeTab}
          onChange={(k) => setActiveTab(k as 'llm' | 'models' | 'search')}
        >
          <Tabs.TabPane key="llm" title={`大模型服务商（${llmProviders.length}）`}>
            <Table
              rowKey="id"
              loading={loading}
              columns={llmColumns}
              data={llmProviders}
              scroll={{ x: 'max(100%, 1120px)' }}
              pagination={false}
              noDataElement={<Empty description="暂未配置大模型服务商" />}
            />
          </Tabs.TabPane>

          <Tabs.TabPane key="models" title={`模型目录（${models.length}）`}>
            <div className="mb-4 flex flex-wrap items-center gap-3">
              <Select
                placeholder="全部服务商"
                allowClear
                style={{ width: 200 }}
                value={filterProviderId}
                onChange={(v) => setFilterProviderId(v)}
                options={llmProviders.map((p) => ({ value: p.id, label: p.name }))}
              />
              <Select
                placeholder="全部模型类型"
                allowClear
                style={{ width: 160 }}
                value={filterModelType}
                onChange={(v) => setFilterModelType(v)}
                options={MODEL_TYPE_OPTIONS}
              />
            </div>
            <Table
              rowKey="id"
              loading={loading}
              columns={modelColumns}
              data={filteredModels}
              scroll={{ x: 'max(100%, 1200px)' }}
              pagination={false}
              noDataElement={<Empty description="暂未配置模型" />}
            />
          </Tabs.TabPane>

          <Tabs.TabPane key="search" title={`联网搜索服务（${searchProviders.length}）`}>
            <Table
              rowKey="id"
              loading={loading}
              columns={searchColumns}
              data={searchProviders}
              scroll={{ x: 'max(100%, 1080px)' }}
              pagination={false}
              noDataElement={<Empty description="暂未配置联网搜索服务" />}
            />
          </Tabs.TabPane>
        </Tabs>
      </Card>

      {/* Provider Drawer */}
      <Drawer
        title={
          editingProvider
            ? `编辑服务商 · ${editingProvider.name}`
            : providerDrawerCategory === 'llm'
              ? '添加大模型服务商'
              : '添加联网搜索服务（Tavily）'
        }
        visible={providerDrawerOpen}
        width={520}
        confirmLoading={savingProvider}
        okText="保存"
        cancelText="取消"
        onOk={() => void handleSaveProvider()}
        onCancel={() => setProviderDrawerOpen(false)}
      >
        <Form<ProviderFormValues> form={providerForm} layout="vertical">
          <Form.Item
            label="服务商名称"
            field="name"
            rules={[{ required: true, message: '请输入服务商名称' }]}
          >
            <Input
              placeholder={
                providerDrawerCategory === 'llm' ? '如 OpenAI 官方 / 企业网关' : '如 Tavily 联网搜索'
              }
            />
          </Form.Item>

          <Form.Item
            label="接口地址"
            field="base_url"
            rules={[
              { required: true, message: '请输入接口地址' },
              {
                match: /^https?:\/\/.+/,
                message: '接口地址须以 http:// 或 https:// 开头',
              },
            ]}
          >
            <Input
              placeholder={
                providerDrawerCategory === 'llm'
                  ? 'https://api.openai.com/v1'
                  : 'https://api.tavily.com 或 https://mcp.tavily.com/mcp'
              }
            />
          </Form.Item>

          <Form.Item
            label={
              editingProvider?.has_api_key
                ? `API 密钥（当前：${editingProvider.api_key_hint || '已配置'}）`
                : 'API 密钥'
            }
            field="api_key"
          >
            <Input.Password
              autoComplete="new-password"
              placeholder={
                editingProvider?.has_api_key
                  ? '留空则保留现有密钥'
                  : providerDrawerCategory === 'llm'
                    ? 'sk-...'
                    : 'tvly-...'
              }
            />
          </Form.Item>

          {editingProvider?.has_api_key && (
            <Form.Item field="clear_api_key" triggerPropName="checked">
              <Checkbox>清除已保存的 API 密钥</Checkbox>
            </Form.Item>
          )}

          <Row gutter={16}>
            <Col span={providerDrawerCategory === 'search' ? 12 : 24}>
              <Form.Item
                label="请求超时"
                field="timeout_seconds"
                rules={[{ required: true, type: 'number', min: 1, max: 1800, message: '范围 1~1800 秒' }]}
              >
                <InputNumber min={1} max={1800} suffix="秒" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            {providerDrawerCategory === 'search' && (
              <Col span={12}>
                <Form.Item
                  label="结果缓存时长"
                  field="cache_ttl_seconds"
                  rules={[{ required: true, type: 'number', min: 0, max: 86400, message: '范围 0~86400 秒' }]}
                >
                  <InputNumber min={0} max={86400} suffix="秒" style={{ width: '100%' }} />
                </Form.Item>
              </Col>
            )}
          </Row>

          <Row gutter={16}>
            <Col span={12}>
              <Form.Item label="设为默认" field="is_default" triggerPropName="checked">
                <Switch />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item label="启用状态" field="enabled" triggerPropName="checked">
                <Switch />
              </Form.Item>
            </Col>
          </Row>
        </Form>
      </Drawer>

      {/* Model Drawer */}
      <Drawer
        title={editingModel ? `编辑模型 · ${editingModel.display_name}` : '添加模型'}
        visible={modelDrawerOpen}
        width={560}
        confirmLoading={savingModel}
        okText="保存"
        cancelText="取消"
        onOk={() => void handleSaveModel()}
        onCancel={() => setModelDrawerOpen(false)}
      >
        <Form<ModelFormValues>
          form={modelForm}
          layout="vertical"
          onValuesChange={(changed) => {
            if (changed.model_type) {
              setSelectedModelType(changed.model_type as ProviderModelType);
            }
          }}
        >
          <Row gutter={16}>
            <Col span={12}>
              <Form.Item
                label="所属服务商"
                field="provider_id"
                rules={[{ required: true, message: '请选择大模型服务商' }]}
              >
                <Select
                  placeholder="选择服务商"
                  options={llmProviders.map((p) => ({ value: p.id, label: p.name }))}
                />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item label="模型类型" field="model_type" rules={[{ required: true, message: '请选择模型类型' }]}>
                <Select options={MODEL_TYPE_OPTIONS} />
              </Form.Item>
            </Col>
          </Row>

          <Row gutter={16}>
            <Col span={12}>
              <Form.Item
                label="模型标识"
                field="model_id"
                rules={[{ required: true, message: '请输入上游模型标识' }]}
              >
                <Input
                  placeholder={
                    selectedModelType === 'embedding' ? 'text-embedding-3-small' : 'gpt-6.2-astra'
                  }
                />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item
                label="显示名称"
                field="display_name"
                rules={[{ required: true, message: '请输入显示名称' }]}
              >
                <Input
                  placeholder={
                    selectedModelType === 'embedding' ? 'Text Embedding 3 Small' : 'GPT-6.2 Astra'
                  }
                />
              </Form.Item>
            </Col>
          </Row>

          {selectedModelType === 'embedding' ? (
            <>
              <Row gutter={16}>
                <Col span={12}>
                  <Form.Item
                    label="向量维度"
                    field="embedding_dimensions"
                    rules={[{ required: true, type: 'number', min: 1, max: 4096, message: '范围 1~4096 维' }]}
                  >
                    <InputNumber min={1} max={4096} suffix="维" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item
                    label="单次最大输入"
                    field="max_input_tokens"
                    rules={[{ required: true, type: 'number', min: 1, max: 1000000, message: '范围 1~1,000,000' }]}
                  >
                    <InputNumber min={1} max={1000000} suffix="tokens" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
              </Row>
              <Row gutter={16}>
                <Col span={12}>
                  <Form.Item label="展示排序" field="sort_order">
                    <InputNumber style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
              </Row>
            </>
          ) : (
            <>
              <Row gutter={16}>
                <Col span={12}>
                  <Form.Item
                    label="最大输入长度"
                    field="max_input_tokens"
                    rules={[{ required: true, type: 'number', min: 1, max: 1000000, message: '范围 1~1,000,000' }]}
                  >
                    <InputNumber min={1} max={1000000} suffix="tokens" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item
                    label="最大输出长度"
                    field="max_output_tokens"
                    rules={[{ required: true, type: 'number', min: 1, max: 128000, message: '范围 1~128,000' }]}
                  >
                    <InputNumber min={1} max={128000} suffix="tokens" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
              </Row>

              <Row gutter={16}>
                <Col span={12}>
                  <Form.Item
                    label="默认思考深度"
                    field="default_reasoning_effort"
                    rules={[{ required: true, message: '请选择默认思考深度' }]}
                  >
                    <Select options={REASONING_EFFORT_OPTIONS} />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item label="展示排序" field="sort_order">
                    <InputNumber style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
              </Row>

              <Row gutter={16}>
                <Col span={12}>
                  <Form.Item
                    label="支持深度思考"
                    field="supports_reasoning"
                    triggerPropName="checked"
                  >
                    <Switch />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item label="支持图像与文档识别" field="supports_vision" triggerPropName="checked">
                    <Switch />
                  </Form.Item>
                </Col>
              </Row>
            </>
          )}

          <Row gutter={16}>
            <Col span={12}>
              <Form.Item label="设为该类型默认" field="is_default" triggerPropName="checked">
                <Switch />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item label="启用状态" field="enabled" triggerPropName="checked">
                <Switch />
              </Form.Item>
            </Col>
          </Row>
        </Form>
      </Drawer>
    </div>
  );
}

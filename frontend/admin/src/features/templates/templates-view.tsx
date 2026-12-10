'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Divider,
  Drawer,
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
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconDelete, IconEdit, IconPlus, IconRefresh } from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatDateTime,
  REASONING_EFFORT_LABEL,
  REASONING_EFFORT_OPTIONS,
  REVIEW_POLICY_LABEL,
  REVIEW_POLICY_OPTIONS,
} from '@/lib/formatters/labels';
import type {
  AssistantTemplate,
  AssistantTemplateInput,
  ProviderModel,
  ReasoningEffort,
  ReviewPolicy,
} from '@/lib/types/admin';

const { Row, Col } = Grid;

interface TemplateFormValues {
  name: string;
  avatar_url: string;
  bio: string;
  system_prompt: string;
  default_model_name: string;
  reasoning_effort: ReasoningEffort;
  max_input_tokens: number;
  max_output_tokens: number;
  compact_percent: number;
  soft_step_warn: number;
  hard_step_grace: number;
  coalesce_ms: number;
  tavily_enabled: boolean;
  review_policy: ReviewPolicy;
  sort_order: number;
}

const DEFAULT_FORM_VALUES: TemplateFormValues = {
  name: '',
  avatar_url: '',
  bio: '',
  system_prompt: '',
  default_model_name: 'gpt-6.2-astra',
  reasoning_effort: 'medium',
  max_input_tokens: 1000000,
  max_output_tokens: 128000,
  compact_percent: 80,
  soft_step_warn: 500,
  hard_step_grace: 50,
  coalesce_ms: 800,
  tavily_enabled: true,
  review_policy: 'default',
  sort_order: 0,
};

export function TemplatesView() {
  const [items, setItems] = useState<AssistantTemplate[]>([]);
  const [models, setModels] = useState<ProviderModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);
  const [drawerVisible, setDrawerVisible] = useState(false);
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState<AssistantTemplate | null>(null);
  const [form] = Form.useForm<TemplateFormValues>();

  const chatModelOptions = useMemo(() => {
    const enabled = models.filter((m) => m.model_type === 'chat' && m.enabled);
    const seen = new Set<string>();
    const opts = enabled
      .filter((m) => {
        if (seen.has(m.model_id)) return false;
        seen.add(m.model_id);
        return true;
      })
      .map((m) => ({
        value: m.model_id,
        label: m.provider_name ? `${m.display_name}（${m.provider_name}）` : m.display_name,
      }));
    if (opts.length === 0) {
      return [{ value: 'gpt-6.2-astra', label: 'GPT-6.2 Astra' }];
    }
    return opts;
  }, [models]);

  useEffect(() => {
    let active = true;
    Promise.all([
      adminApi.listTemplates(),
      adminApi.listModels({ model_type: 'chat' }).catch(() => ({ items: [] as ProviderModel[] })),
    ])
      .then(([res, modelRes]) => {
        if (!active) return;
        setItems(res.items ?? []);
        setModels(modelRes.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载助手模板失败');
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

  const openCreateDrawer = () => {
    setEditing(null);
    form.resetFields();
    form.setFieldsValue(DEFAULT_FORM_VALUES);
    setDrawerVisible(true);
  };

  const openEditDrawer = (tpl: AssistantTemplate) => {
    setEditing(tpl);
    form.resetFields();
    const mc = tpl.default_model_config;
    const tc = tpl.default_tool_config;
    form.setFieldsValue({
      name: tpl.name,
      avatar_url: tpl.avatar_url ?? '',
      bio: tpl.bio ?? '',
      system_prompt: tpl.system_prompt ?? '',
      default_model_name: tpl.default_model_name || chatModelOptions[0]?.value || 'gpt-6.2-astra',
      reasoning_effort: mc?.reasoning_effort || 'medium',
      max_input_tokens: mc?.max_input_tokens || 1000000,
      max_output_tokens: mc?.max_output_tokens || 128000,
      compact_percent: Math.round((mc?.compact_ratio ?? 0.8) * 100),
      soft_step_warn: mc?.soft_step_warn || 500,
      hard_step_grace: mc?.hard_step_grace || 50,
      coalesce_ms: mc?.coalesce_ms ?? 800,
      tavily_enabled: tc?.tavily_enabled ?? true,
      review_policy: tc?.review_policy || 'default',
      sort_order: tpl.sort_order ?? 0,
    });
    setDrawerVisible(true);
  };

  const handleSave = async () => {
    let values: TemplateFormValues;
    try {
      values = await form.validate();
    } catch {
      return;
    }
    const payload: AssistantTemplateInput = {
      name: values.name.trim(),
      avatar_url: values.avatar_url?.trim() ?? '',
      bio: values.bio?.trim() ?? '',
      system_prompt: values.system_prompt?.trim() ?? '',
      default_model_name: values.default_model_name.trim(),
      default_model_config: {
        max_input_tokens: values.max_input_tokens,
        max_output_tokens: values.max_output_tokens,
        compact_ratio: Number((values.compact_percent / 100).toFixed(4)),
        reasoning_effort: values.reasoning_effort,
        soft_step_warn: values.soft_step_warn,
        hard_step_grace: values.hard_step_grace,
        coalesce_ms: values.coalesce_ms,
      },
      default_tool_config: {
        tavily_enabled: values.tavily_enabled,
        mcp_ids: editing?.default_tool_config?.mcp_ids ?? [],
        review_policy: values.review_policy,
      },
      sort_order: values.sort_order ?? 0,
    };

    setSaving(true);
    try {
      if (editing) {
        await adminApi.updateTemplate(editing.id, payload);
        Message.success('模板已更新');
      } else {
        await adminApi.createTemplate(payload);
        Message.success('模板已创建');
      }
      setDrawerVisible(false);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '保存模板失败');
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = (tpl: AssistantTemplate) => {
    Modal.confirm({
      title: `删除助手模板 · ${tpl.name}`,
      content: '删除后用户将无法再基于此模板新建助手，已创建的助手不受影响。',
      okText: '确认删除',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        try {
          await adminApi.deleteTemplate(tpl.id);
          Message.success('已删除');
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '删除失败');
          throw err;
        }
      },
    });
  };

  const columns: TableColumnProps<AssistantTemplate>[] = [
    {
      title: '模板名称',
      dataIndex: 'name',
      width: 240,
      render: (_, record) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">{record.name}</span>
          {record.bio ? (
            <span className="line-clamp-1 text-xs text-[var(--color-text-3)]">{record.bio}</span>
          ) : null}
        </div>
      ),
    },
    {
      title: '默认模型',
      dataIndex: 'default_model_name',
      width: 160,
    },
    {
      title: '思考深度',
      width: 100,
      render: (_, record) =>
        REASONING_EFFORT_LABEL[record.default_model_config?.reasoning_effort] ?? '标准',
    },
    {
      title: '联网搜索',
      width: 100,
      render: (_, record) =>
        record.default_tool_config?.tavily_enabled ? (
          <Tag color="green">已开启</Tag>
        ) : (
          <Tag color="gray">已关闭</Tag>
        ),
    },
    {
      title: '审核策略',
      width: 110,
      render: (_, record) =>
        REVIEW_POLICY_LABEL[record.default_tool_config?.review_policy] ?? '标准审核',
    },
    {
      title: '排序',
      dataIndex: 'sort_order',
      width: 80,
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 180,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '操作',
      width: 150,
      fixed: 'right',
      render: (_, record) => (
        <Space size={4}>
          <Button
            type="text"
            size="small"
            icon={<IconEdit />}
            onClick={() => openEditDrawer(record)}
          >
            编辑
          </Button>
          <Button
            type="text"
            size="small"
            status="danger"
            icon={<IconDelete />}
            onClick={() => handleDelete(record)}
          >
            删除
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">助手模板</h1>
        <Space>
          <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
            刷新
          </Button>
          <Button type="primary" icon={<IconPlus />} onClick={openCreateDrawer}>
            新建模板
          </Button>
        </Space>
      </div>

      <Card>
        <Table
          rowKey="id"
          loading={loading}
          columns={columns}
          data={items}
          scroll={{ x: 'max(100%, 1080px)' }}
          pagination={false}
        />
      </Card>

      <Drawer
        title={editing ? `编辑助手模板 · ${editing.name}` : '新建助手模板'}
        visible={drawerVisible}
        width={640}
        confirmLoading={saving}
        okText="保存"
        cancelText="取消"
        onOk={() => void handleSave()}
        onCancel={() => setDrawerVisible(false)}
      >
        <Form<TemplateFormValues> form={form} layout="vertical">
          <Row gutter={16}>
            <Col span={16}>
              <Form.Item
                label="模板名称"
                field="name"
                rules={[{ required: true, message: '请输入模板名称' }]}
              >
                <Input placeholder="如 效率助理" />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item label="展示排序" field="sort_order">
                <InputNumber style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>

          <Form.Item label="简介" field="bio">
            <Input placeholder="一句话介绍助手专长" />
          </Form.Item>

          <Form.Item label="头像地址" field="avatar_url">
            <Input placeholder="可选图片地址" allowClear />
          </Form.Item>

          <Form.Item
            label="系统提示词"
            field="system_prompt"
            rules={[{ required: true, message: '请输入系统提示词' }]}
          >
            <Input.TextArea autoSize={{ minRows: 4, maxRows: 10 }} placeholder="定义助手角色、语气与行为规范" />
          </Form.Item>

          <Divider orientation="left">模型与运行参数</Divider>

          <Row gutter={16}>
            <Col span={12}>
              <Form.Item
                label="默认模型"
                field="default_model_name"
                rules={[{ required: true, message: '请选择默认模型' }]}
              >
                <Select
                  showSearch
                  allowCreate
                  placeholder="选择或输入模型"
                  options={chatModelOptions}
                />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item
                label="默认思考深度"
                field="reasoning_effort"
                rules={[{ required: true, message: '请选择默认思考深度' }]}
              >
                <Select options={REASONING_EFFORT_OPTIONS} />
              </Form.Item>
            </Col>
          </Row>

          <Row gutter={16}>
            <Col span={8}>
              <Form.Item
                label="最大输入长度"
                field="max_input_tokens"
                rules={[{ required: true, type: 'number', min: 1, max: 1000000, message: '范围 1~1,000,000' }]}
              >
                <InputNumber min={1} max={1000000} suffix="tokens" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                label="最大输出长度"
                field="max_output_tokens"
                rules={[{ required: true, type: 'number', min: 1, max: 128000, message: '范围 1~128000' }]}
              >
                <InputNumber min={1} max={128000} suffix="tokens" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                label="自动压缩阈值"
                field="compact_percent"
                rules={[{ required: true, type: 'number', min: 1, max: 95, message: '范围 1~95%' }]}
              >
                <InputNumber min={1} max={95} suffix="%" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>

          <Row gutter={16}>
            <Col span={8}>
              <Form.Item
                label="步数提醒阈值"
                field="soft_step_warn"
                rules={[{ required: true, type: 'number', min: 1, message: '请输入大于 0 的整数' }]}
              >
                <InputNumber min={1} suffix="步" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                label="超步宽限上限"
                field="hard_step_grace"
                rules={[{ required: true, type: 'number', min: 1, message: '请输入大于 0 的整数' }]}
              >
                <InputNumber min={1} suffix="步" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                label="消息合并窗口"
                field="coalesce_ms"
                rules={[{ required: true, type: 'number', min: 0, message: '不能小于 0 毫秒' }]}
              >
                <InputNumber min={0} suffix="毫秒" style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>

          <Divider orientation="left">工具与审核</Divider>

          <Row gutter={16}>
            <Col span={12}>
              <Form.Item label="开启联网搜索" field="tavily_enabled" triggerPropName="checked">
                <Switch />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item label="高危操作审核策略" field="review_policy">
                <Select options={[...REVIEW_POLICY_OPTIONS]} />
              </Form.Item>
            </Col>
          </Row>
        </Form>
      </Drawer>
    </div>
  );
}

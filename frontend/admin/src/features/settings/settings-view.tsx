'use client';

import { useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Form,
  Grid,
  InputNumber,
  Message,
  Modal,
  Result,
  Select,
  Space,
  Spin,
  Tooltip,
} from '@arco-design/web-react';
import { IconQuestionCircle, IconRefresh, IconSave } from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { REASONING_EFFORT_OPTIONS } from '@/lib/formatters/labels';
import type { ProviderModel, ReasoningEffort, SystemSettingsMap } from '@/lib/types/admin';

const { Row, Col } = Grid;

interface SettingsFormValues {
  default_model: string;
  default_reasoning_effort: ReasoningEffort;
  reviewer_model: string;
  reviewer_reasoning_effort: ReasoningEffort;
  curator_model: string;
  curator_reasoning_effort: ReasoningEffort;
  compact_model: string;
  compact_reasoning_effort: ReasoningEffort;
  summary_model: string;
  summary_reasoning_effort: ReasoningEffort;
  embedding_model: string;
  max_input_tokens: number;
  max_output_tokens: number;
  compact_percent: number;
  soft_step_warn: number;
  hard_step_grace: number;
  coalesce_ms: number;
}

const DEFAULT_VALUES: SettingsFormValues = {
  default_model: 'gpt-6.2-astra',
  default_reasoning_effort: 'medium',
  reviewer_model: 'gpt-6.2-astra',
  reviewer_reasoning_effort: 'low',
  curator_model: 'gpt-6.2-astra',
  curator_reasoning_effort: 'low',
  compact_model: 'gpt-6.2-astra',
  compact_reasoning_effort: 'low',
  summary_model: 'gpt-6.2-astra',
  summary_reasoning_effort: 'low',
  embedding_model: 'text-embedding-3-small',
  max_input_tokens: 1000000,
  max_output_tokens: 128000,
  compact_percent: 80,
  soft_step_warn: 500,
  hard_step_grace: 50,
  coalesce_ms: 800,
};

function readString(raw: unknown, fallback: string): string {
  return typeof raw === 'string' && raw.trim() ? raw.trim() : fallback;
}

function readNumber(raw: unknown, fallback: number): number {
  return typeof raw === 'number' && !Number.isNaN(raw) ? raw : fallback;
}

function readEffort(raw: unknown, fallback: ReasoningEffort): ReasoningEffort {
  const allowed: ReasoningEffort[] = ['none', 'low', 'medium', 'high', 'xhigh', 'max'];
  return typeof raw === 'string' && allowed.includes(raw as ReasoningEffort)
    ? (raw as ReasoningEffort)
    : fallback;
}

function parseSettingsToForm(settings: SystemSettingsMap): SettingsFormValues {
  const compactRatio = readNumber(settings.compact_ratio, 0.8);
  return {
    default_model: readString(settings.default_model, DEFAULT_VALUES.default_model),
    default_reasoning_effort: readEffort(
      settings.default_reasoning_effort,
      DEFAULT_VALUES.default_reasoning_effort,
    ),
    reviewer_model: readString(settings.reviewer_model, DEFAULT_VALUES.reviewer_model),
    reviewer_reasoning_effort: readEffort(
      settings.reviewer_reasoning_effort,
      DEFAULT_VALUES.reviewer_reasoning_effort,
    ),
    curator_model: readString(settings.curator_model, DEFAULT_VALUES.curator_model),
    curator_reasoning_effort: readEffort(
      settings.curator_reasoning_effort,
      DEFAULT_VALUES.curator_reasoning_effort,
    ),
    compact_model: readString(settings.compact_model, DEFAULT_VALUES.compact_model),
    compact_reasoning_effort: readEffort(
      settings.compact_reasoning_effort,
      DEFAULT_VALUES.compact_reasoning_effort,
    ),
    summary_model: readString(settings.summary_model, DEFAULT_VALUES.summary_model),
    summary_reasoning_effort: readEffort(
      settings.summary_reasoning_effort,
      DEFAULT_VALUES.summary_reasoning_effort,
    ),
    embedding_model: readString(settings.embedding_model, DEFAULT_VALUES.embedding_model),
    max_input_tokens: readNumber(settings.max_input_tokens, DEFAULT_VALUES.max_input_tokens),
    max_output_tokens: readNumber(settings.max_output_tokens, DEFAULT_VALUES.max_output_tokens),
    compact_percent: Math.round(compactRatio * 100),
    soft_step_warn: readNumber(settings.soft_step_warn, DEFAULT_VALUES.soft_step_warn),
    hard_step_grace: readNumber(settings.hard_step_grace, DEFAULT_VALUES.hard_step_grace),
    coalesce_ms: readNumber(settings.coalesce_ms, DEFAULT_VALUES.coalesce_ms),
  };
}

export function SettingsView() {
  const [form] = Form.useForm<SettingsFormValues>();
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);

  useEffect(() => {
    if (!dirty) return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [dirty]);
  const [baseline, setBaseline] = useState<SettingsFormValues>(DEFAULT_VALUES);
  const [models, setModels] = useState<ProviderModel[]>([]);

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

  const embeddingModelOptions = useMemo(() => {
    const enabled = models.filter((m) => m.model_type === 'embedding' && m.enabled);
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
      return [{ value: 'text-embedding-3-small', label: 'Text Embedding 3 Small' }];
    }
    return opts;
  }, [models]);

  useEffect(() => {
    let active = true;
    Promise.all([
      adminApi.getSettings(),
      adminApi.listModels().catch(() => ({ items: [] as ProviderModel[] })),
    ])
      .then(([res, modelRes]) => {
        if (!active) return;
        setModels(modelRes.items ?? []);
        const parsed = parseSettingsToForm(res.settings ?? {});
        setBaseline(parsed);
        form.setFieldsValue(parsed);
        setDirty(false);
        setLoadError(false);
      })
      .catch((err) => {
        if (active) {
          setLoadError(true);
          Message.error(err instanceof ApiError ? err.message : '加载系统参数失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [form, reloadTick]);

  const handleSave = async () => {
    let values: SettingsFormValues;
    try {
      values = await form.validate();
    } catch {
      return;
    }
    Modal.confirm({
      title: '确认保存系统参数配置',
      content: '保存后将立即影响新对话与后台任务的默认模型及运行保护阈值。',
      okText: '确认保存',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        setSaving(true);
        try {
          const payload: SystemSettingsMap = {
            default_model: values.default_model.trim(),
            default_reasoning_effort: values.default_reasoning_effort,
            reviewer_model: values.reviewer_model.trim(),
            reviewer_reasoning_effort: values.reviewer_reasoning_effort,
            curator_model: values.curator_model.trim(),
            curator_reasoning_effort: values.curator_reasoning_effort,
            compact_model: values.compact_model.trim(),
            compact_reasoning_effort: values.compact_reasoning_effort,
            summary_model: values.summary_model.trim(),
            summary_reasoning_effort: values.summary_reasoning_effort,
            embedding_model: values.embedding_model.trim(),
            max_input_tokens: values.max_input_tokens,
            max_output_tokens: values.max_output_tokens,
            compact_ratio: Number((values.compact_percent / 100).toFixed(4)),
            soft_step_warn: values.soft_step_warn,
            hard_step_grace: values.hard_step_grace,
            coalesce_ms: values.coalesce_ms,
          };
          const res = await adminApi.updateSettings(payload);
          const next = parseSettingsToForm(res.settings ?? payload);
          setBaseline(next);
          form.setFieldsValue(next);
          setDirty(false);
          Message.success('系统参数已保存');
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '保存系统参数失败');
          throw err;
        } finally {
          setSaving(false);
        }
      },
    });
  };

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">系统参数配置</h1>
        <Space>
          <Button
            icon={<IconRefresh />}
            disabled={!dirty || saving}
            onClick={() => {
              form.setFieldsValue(baseline);
              setDirty(false);
            }}
          >
            恢复当前配置
          </Button>
          <Button
            type="primary"
            icon={<IconSave />}
            loading={saving}
            disabled={!dirty}
            onClick={() => void handleSave()}
          >
            保存配置
          </Button>
        </Space>
      </div>

      {loading ? (
        <Card>
          <div className="flex justify-center py-16">
            <Spin size={28} />
          </div>
        </Card>
      ) : loadError ? (
        <Card>
          <Result
            status="error"
            title="系统参数加载失败"
            extra={
              <Button
                type="primary"
                onClick={() => {
                  setLoading(true);
                  setLoadError(false);
                  setReloadTick((n) => n + 1);
                }}
              >
                重新加载
              </Button>
            }
          />
        </Card>
      ) : (
        <Form<SettingsFormValues>
          form={form}
          layout="vertical"
          onValuesChange={(_, allValues) => {
            setDirty(JSON.stringify(allValues) !== JSON.stringify(baseline));
          }}
        >
          <div className="space-y-4">
            <Card title="默认模型与思考深度">
              <Row gutter={[16, 4]}>
                <Col xs={24} md={12}>
                  <Form.Item
                    label="默认对话模型"
                    field="default_model"
                    rules={[{ required: true, message: '请选择默认对话模型' }]}
                  >
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入模型"
                      options={chatModelOptions}
                    />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item
                    label="默认思考深度"
                    field="default_reasoning_effort"
                    rules={[{ required: true, message: '请选择默认思考深度' }]}
                  >
                    <Select options={REASONING_EFFORT_OPTIONS} />
                  </Form.Item>
                </Col>

                <Col xs={24} md={12}>
                  <Form.Item
                    label="高危操作审核模型"
                    field="reviewer_model"
                    rules={[{ required: true, message: '请选择审核模型' }]}
                  >
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入模型"
                      options={chatModelOptions}
                    />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item
                    label="审核思考深度"
                    field="reviewer_reasoning_effort"
                    rules={[{ required: true, message: '请选择审核思考深度' }]}
                  >
                    <Select options={REASONING_EFFORT_OPTIONS} />
                  </Form.Item>
                </Col>

                <Col xs={24} md={12}>
                  <Form.Item
                    label="记忆整理模型"
                    field="curator_model"
                    rules={[{ required: true, message: '请选择记忆整理模型' }]}
                  >
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入模型"
                      options={chatModelOptions}
                    />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item
                    label="记忆整理思考深度"
                    field="curator_reasoning_effort"
                    rules={[{ required: true, message: '请选择记忆整理思考深度' }]}
                  >
                    <Select options={REASONING_EFFORT_OPTIONS} />
                  </Form.Item>
                </Col>

                <Col xs={24} md={12}>
                  <Form.Item
                    label="上下文摘要模型"
                    field="compact_model"
                    rules={[{ required: true, message: '请选择摘要模型' }]}
                  >
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入模型"
                      options={chatModelOptions}
                    />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item
                    label="摘要思考深度"
                    field="compact_reasoning_effort"
                    rules={[{ required: true, message: '请选择摘要思考深度' }]}
                  >
                    <Select options={REASONING_EFFORT_OPTIONS} />
                  </Form.Item>
                </Col>

                <Col xs={24} md={12}>
                  <Form.Item
                    label="阶段摘要模型"
                    field="summary_model"
                    rules={[{ required: true, message: '请选择阶段摘要模型' }]}
                  >
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入模型"
                      options={chatModelOptions}
                    />
                  </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                  <Form.Item
                    label="阶段摘要思考深度"
                    field="summary_reasoning_effort"
                    rules={[{ required: true, message: '请选择阶段摘要思考深度' }]}
                  >
                    <Select options={REASONING_EFFORT_OPTIONS} />
                  </Form.Item>
                </Col>

                <Col xs={24} md={12}>
                  <Form.Item
                    label="记忆向量检索模型"
                    field="embedding_model"
                    rules={[{ required: true, message: '请选择向量检索模型' }]}
                  >
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入向量模型"
                      options={embeddingModelOptions}
                    />
                  </Form.Item>
                </Col>
              </Row>
            </Card>

            <Card title="上下文容量与自动压缩">
              <Row gutter={[16, 4]}>
                <Col xs={24} md={8}>
                  <Form.Item
                    label="单次最大输入长度"
                    field="max_input_tokens"
                    rules={[{ required: true, type: 'number', min: 1, max: 1000000, message: '范围 1 至 1,000,000' }]}
                  >
                    <InputNumber min={1} max={1000000} suffix="tokens" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
                <Col xs={24} md={8}>
                  <Form.Item
                    label="单次最大输出长度"
                    field="max_output_tokens"
                    rules={[{ required: true, type: 'number', min: 1, max: 128000, message: '范围 1 至 128,000' }]}
                  >
                    <InputNumber min={1} max={128000} suffix="tokens" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
                <Col xs={24} md={8}>
                  <Form.Item
                    label={
                      <Space size={4}>
                        <span>自动压缩触发比例</span>
                        <Tooltip content="上下文用量达到该比例时自动整理历史摘要">
                          <IconQuestionCircle style={{ color: 'var(--color-text-3)' }} />
                        </Tooltip>
                      </Space>
                    }
                    field="compact_percent"
                    rules={[{ required: true, type: 'number', min: 1, max: 95, message: '范围 1% 至 95%' }]}
                  >
                    <InputNumber min={1} max={95} suffix="%" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
              </Row>
            </Card>

            <Card title="长对话运行保护">
              <Row gutter={[16, 4]}>
                <Col xs={24} md={8}>
                  <Form.Item
                    label="步数提醒阈值"
                    field="soft_step_warn"
                    rules={[{ required: true, type: 'number', min: 1, message: '须为正整数' }]}
                  >
                    <InputNumber min={1} suffix="步" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
                <Col xs={24} md={8}>
                  <Form.Item
                    label={
                      <Space size={4}>
                        <span>超步宽限上限</span>
                        <Tooltip content="达到步数提醒阈值后最多继续执行的步数上限">
                          <IconQuestionCircle style={{ color: 'var(--color-text-3)' }} />
                        </Tooltip>
                      </Space>
                    }
                    field="hard_step_grace"
                    rules={[{ required: true, type: 'number', min: 1, message: '须为正整数' }]}
                  >
                    <InputNumber min={1} suffix="步" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
                <Col xs={24} md={8}>
                  <Form.Item
                    label="连续消息合并窗口"
                    field="coalesce_ms"
                    rules={[{ required: true, type: 'number', min: 0, message: '不能小于 0' }]}
                  >
                    <InputNumber min={0} suffix="毫秒" style={{ width: '100%' }} />
                  </Form.Item>
                </Col>
              </Row>
            </Card>
          </div>
        </Form>
      )}
    </div>
  );
}

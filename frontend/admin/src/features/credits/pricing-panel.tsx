'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Drawer,
  Empty,
  Grid,
  InputNumber,
  Message,
  Modal,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import {
  IconCheck,
  IconDelete,
  IconHistory,
  IconPlus,
  IconRefresh,
} from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatDateTime,
  formatUsdMicros,
  microsToUsdNumber,
  usdToMicros,
} from '@/lib/formatters/labels';
import type {
  CreditPrice,
  CreditPriceBook,
  CreditPriceInput,
  ProviderModel,
} from '@/lib/types/admin';

const { Row, Col } = Grid;

const MILLION = 1_000_000;
const MINUTE_SECONDS = 60;

interface ModelRateRow {
  key: string;
  modelId: string;
  inputUsd: number;
  cachedUsd: number;
  outputUsd: number;
}

interface PricingFormState {
  defaultInputUsd: number;
  defaultCachedUsd: number;
  defaultOutputUsd: number;
  modelOverrides: ModelRateRow[];
  searchDefaultUsd: number;
  searchQueryUsd?: number;
  searchExtractUsd?: number;
  sandboxMinuteUsd: number;
}

const DEFAULT_FORM_STATE: PricingFormState = {
  defaultInputUsd: 1,
  defaultCachedUsd: 0.25,
  defaultOutputUsd: 4,
  modelOverrides: [],
  searchDefaultUsd: 0.005,
  searchQueryUsd: undefined,
  searchExtractUsd: undefined,
  sandboxMinuteUsd: 0.002,
};

function parsePricesToState(prices: CreditPrice[]): PricingFormState {
  const next: PricingFormState = {
    ...DEFAULT_FORM_STATE,
    modelOverrides: [],
  };
  const modelMap = new Map<string, ModelRateRow>();

  for (const p of prices) {
    const dims = p.dimensions ?? {};
    const dimKeys = Object.keys(dims);
    if (p.product_key === 'llm.chat') {
      const perMillionMicros =
        p.unit_size === MILLION
          ? p.usd_micros_per_unit
          : Math.round((p.usd_micros_per_unit * MILLION) / Math.max(1, p.unit_size));
      const usdVal = microsToUsdNumber(perMillionMicros);

      if (dimKeys.length === 0) {
        if (p.meter === 'input_tokens') next.defaultInputUsd = usdVal;
        if (p.meter === 'cached_input_tokens') next.defaultCachedUsd = usdVal;
        if (p.meter === 'output_tokens') next.defaultOutputUsd = usdVal;
      } else if (dims.model_id) {
        const modelId = dims.model_id;
        const row = modelMap.get(modelId) ?? {
          key: `model:${modelId}`,
          modelId,
          inputUsd: next.defaultInputUsd,
          cachedUsd: next.defaultCachedUsd,
          outputUsd: next.defaultOutputUsd,
        };
        if (p.meter === 'input_tokens') row.inputUsd = usdVal;
        if (p.meter === 'cached_input_tokens') row.cachedUsd = usdVal;
        if (p.meter === 'output_tokens') row.outputUsd = usdVal;
        modelMap.set(modelId, row);
      }
    } else if (p.product_key === 'search.tavily' && p.meter === 'calls') {
      const perCallMicros =
        p.unit_size === 1
          ? p.usd_micros_per_unit
          : Math.round(p.usd_micros_per_unit / Math.max(1, p.unit_size));
      const usdVal = microsToUsdNumber(perCallMicros);
      if (dimKeys.length === 0) {
        next.searchDefaultUsd = usdVal;
      } else if (dims.operation === 'search') {
        next.searchQueryUsd = usdVal;
      } else if (dims.operation === 'extract') {
        next.searchExtractUsd = usdVal;
      }
    } else if (p.product_key === 'sandbox.runtime' && p.meter === 'seconds') {
      if (dimKeys.length === 0) {
        const perMinMicros =
          p.unit_size === MINUTE_SECONDS
            ? p.usd_micros_per_unit
            : Math.round((p.usd_micros_per_unit * MINUTE_SECONDS) / Math.max(1, p.unit_size));
        next.sandboxMinuteUsd = microsToUsdNumber(perMinMicros);
      }
    }
  }

  next.modelOverrides = Array.from(modelMap.values());
  return next;
}

function buildPricesFromState(state: PricingFormState): { ok: true; prices: CreditPriceInput[] } | { ok: false; error: string } {
  const prices: CreditPriceInput[] = [];

  const pushRate = (
    product_key: string,
    meter: string,
    unit_size: number,
    usdValue: number | undefined,
    label: string,
    dimensions?: Record<string, string>,
  ): string | null => {
    const micros = usdToMicros(usdValue);
    if (micros === null || micros < 0) {
      return `${label} 必须为非负美元数值（最多 6 位小数）`;
    }
    prices.push({
      product_key,
      meter,
      dimensions: dimensions && Object.keys(dimensions).length > 0 ? dimensions : undefined,
      unit_size,
      usd_micros_per_unit: micros,
    });
    return null;
  };

  for (const err of [
    pushRate('llm.chat', 'input_tokens', MILLION, state.defaultInputUsd, '默认非缓存输入单价'),
    pushRate('llm.chat', 'cached_input_tokens', MILLION, state.defaultCachedUsd, '默认缓存输入单价'),
    pushRate('llm.chat', 'output_tokens', MILLION, state.defaultOutputUsd, '默认模型输出单价'),
    pushRate('search.tavily', 'calls', 1, state.searchDefaultUsd, '联网搜索默认单价'),
    pushRate('sandbox.runtime', 'seconds', MINUTE_SECONDS, state.sandboxMinuteUsd, '云桌面运行单价'),
  ]) {
    if (err) return { ok: false, error: err };
  }

  if (state.searchQueryUsd !== undefined && state.searchQueryUsd !== null) {
    const err = pushRate('search.tavily', 'calls', 1, state.searchQueryUsd, '联网搜索（检索）单价', {
      operation: 'search',
    });
    if (err) return { ok: false, error: err };
  }
  if (state.searchExtractUsd !== undefined && state.searchExtractUsd !== null) {
    const err = pushRate('search.tavily', 'calls', 1, state.searchExtractUsd, '网页抓取单价', {
      operation: 'extract',
    });
    if (err) return { ok: false, error: err };
  }

  const seenModels = new Set<string>();
  for (const row of state.modelOverrides) {
    const modelId = row.modelId.trim();
    if (!modelId) {
      return { ok: false, error: '请选择或填写独立定价的模型名称' };
    }
    if (seenModels.has(modelId)) {
      return { ok: false, error: `模型「${modelId}」存在重复定价行` };
    }
    seenModels.add(modelId);
    const dims = { model_id: modelId };
    for (const err of [
      pushRate('llm.chat', 'input_tokens', MILLION, row.inputUsd, `${modelId} 输入单价`, dims),
      pushRate('llm.chat', 'cached_input_tokens', MILLION, row.cachedUsd, `${modelId} 缓存输入单价`, dims),
      pushRate('llm.chat', 'output_tokens', MILLION, row.outputUsd, `${modelId} 输出单价`, dims),
    ]) {
      if (err) return { ok: false, error: err };
    }
  }

  return { ok: true, prices };
}

export function PricingPanel() {
  const [books, setBooks] = useState<CreditPriceBook[]>([]);
  const [activeBook, setActiveBook] = useState<CreditPriceBook | null>(null);
  const [chatModels, setChatModels] = useState<ProviderModel[]>([]);
  const [formState, setFormState] = useState<PricingFormState>(DEFAULT_FORM_STATE);
  const [loading, setLoading] = useState(true);
  const [publishing, setPublishing] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [loadingVersionId, setLoadingVersionId] = useState<string | null>(null);
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    let active = true;
    Promise.all([
      adminApi.listPriceBooks(),
      adminApi.listModels({ model_type: 'chat' }).catch(() => ({ items: [] })),
    ])
      .then(([pbRes, modelRes]) => {
        if (!active) return;
        setBooks(pbRes.items ?? []);
        setActiveBook(pbRes.active ?? null);
        if (pbRes.active_prices) {
          setFormState(parsePricesToState(pbRes.active_prices));
        }
        setChatModels(modelRes.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载价格配置失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [reloadTick]);

  const handleReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const modelOptions = useMemo(() => {
    const seen = new Set<string>();
    const opts: { value: string; label: string }[] = [];
    for (const m of chatModels) {
      if (seen.has(m.model_id)) continue;
      seen.add(m.model_id);
      opts.push({
        value: m.model_id,
        label: m.display_name && m.display_name !== m.model_id
          ? `${m.display_name} (${m.model_id})`
          : m.model_id,
      });
    }
    for (const row of formState.modelOverrides) {
      if (row.modelId && !seen.has(row.modelId)) {
        seen.add(row.modelId);
        opts.push({ value: row.modelId, label: row.modelId });
      }
    }
    return opts;
  }, [chatModels, formState.modelOverrides]);

  const addModelOverride = () => {
    const used = new Set(formState.modelOverrides.map((r) => r.modelId));
    const nextModel = chatModels.find((m) => !used.has(m.model_id))?.model_id ?? '';
    setFormState((prev) => ({
      ...prev,
      modelOverrides: [
        ...prev.modelOverrides,
        {
          key: `row-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
          modelId: nextModel,
          inputUsd: prev.defaultInputUsd,
          cachedUsd: prev.defaultCachedUsd,
          outputUsd: prev.defaultOutputUsd,
        },
      ],
    }));
  };

  const updateModelRow = (key: string, patch: Partial<ModelRateRow>) => {
    setFormState((prev) => ({
      ...prev,
      modelOverrides: prev.modelOverrides.map((row) =>
        row.key === key ? { ...row, ...patch } : row,
      ),
    }));
  };

  const removeModelRow = (key: string) => {
    setFormState((prev) => ({
      ...prev,
      modelOverrides: prev.modelOverrides.filter((row) => row.key !== key),
    }));
  };

  const handleLoadVersion = async (book: CreditPriceBook) => {
    setLoadingVersionId(book.id);
    try {
      const res = await adminApi.getPriceBook(book.id);
      setFormState(parsePricesToState(res.prices ?? []));
      setHistoryOpen(false);
      Message.success(`已载入第 ${book.version} 版价格配置到编辑器`);
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '读取历史版本失败');
    } finally {
      setLoadingVersionId(null);
    }
  };

  const handlePublish = () => {
    const built = buildPricesFromState(formState);
    if (!built.ok) {
      Message.error(built.error);
      return;
    }

    Modal.confirm({
      title: '确认发布新价格表',
      content: '发布后将立即生效，后续所有模型对话、联网检索与云桌面扣费都将按新单价结算。',
      okText: '确认发布',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        setPublishing(true);
        try {
          const res = await adminApi.createPriceBook({
            publish: true,
            prices: built.prices,
          });
          setActiveBook(res.book);
          if (res.prices) {
            setFormState(parsePricesToState(res.prices));
          }
          Message.success(`价格表 v${res.book.version} 已发布并立即生效`);
          handleReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '发布价格表失败');
        } finally {
          setPublishing(false);
        }
      },
    });
  };

  const historyColumns: TableColumnProps<CreditPriceBook>[] = [
    {
      title: '版本',
      dataIndex: 'version',
      width: 90,
      render: (v: number) => <span className="tabular-nums font-medium">v{v}</span>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (status: CreditPriceBook['status']) =>
        status === 'active' ? (
          <Tag color="green">当前生效</Tag>
        ) : status === 'draft' ? (
          <Tag color="arcoblue">草稿</Tag>
        ) : (
          <Tag color="gray">已归档</Tag>
        ),
    },
    {
      title: '生效时间',
      dataIndex: 'effective_from',
      render: (val: string) => <span className="tabular-nums">{formatDateTime(val)}</span>,
    },
    {
      title: '操作',
      width: 140,
      render: (_, row) => (
        <Button
          size="small"
          type="text"
          loading={loadingVersionId === row.id}
          onClick={() => void handleLoadVersion(row)}
        >
          载入编辑
        </Button>
      ),
    },
  ];

  const previewMicros = (usd?: number) => {
    const m = usdToMicros(usd);
    if (m === null) return '—';
    return `${formatUsdMicros(m)}（${m.toLocaleString('en-US')} micros）`;
  };

  return (
    <Spin loading={loading} style={{ display: 'block' }}>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Space>
          {activeBook ? (
            <Tag color="green">当前生效 · v{activeBook.version}</Tag>
          ) : (
            <Tag color="orange">未发布价格表</Tag>
          )}
          {activeBook ? (
            <span className="text-xs text-[var(--color-text-3)] tabular-nums">
              生效于 {formatDateTime(activeBook.effective_from)}
            </span>
          ) : null}
        </Space>
        <Space>
          <Button icon={<IconRefresh />} onClick={handleReload}>
            重置
          </Button>
          <Button icon={<IconHistory />} onClick={() => setHistoryOpen(true)}>
            历史版本
          </Button>
          <Button
            type="primary"
            icon={<IconCheck />}
            loading={publishing}
            onClick={handlePublish}
          >
            发布新价格
          </Button>
        </Space>
      </div>

      <Space direction="vertical" size={16} style={{ width: '100%' }}>
        {/* 1. 对话模型默认单价 */}
        <Card title="对话模型默认单价（每 100 万 Tokens）">
          <Row gutter={[16, 16]}>
            <Col xs={24} md={8}>
              <div className="mb-1.5 text-sm font-medium">非缓存输入</div>
              <InputNumber
                prefix="$"
                suffix="/ 1M"
                min={0}
                precision={6}
                step={0.1}
                value={formState.defaultInputUsd}
                onChange={(val) =>
                  setFormState((prev) => ({ ...prev, defaultInputUsd: Number(val ?? 0) }))
                }
                style={{ width: '100%' }}
              />
              <div className="mt-1 text-xs text-[var(--color-text-3)] tabular-nums">
                {previewMicros(formState.defaultInputUsd)}
              </div>
            </Col>

            <Col xs={24} md={8}>
              <div className="mb-1.5 text-sm font-medium">缓存命中输入</div>
              <InputNumber
                prefix="$"
                suffix="/ 1M"
                min={0}
                precision={6}
                step={0.05}
                value={formState.defaultCachedUsd}
                onChange={(val) =>
                  setFormState((prev) => ({ ...prev, defaultCachedUsd: Number(val ?? 0) }))
                }
                style={{ width: '100%' }}
              />
              <div className="mt-1 text-xs text-[var(--color-text-3)] tabular-nums">
                {previewMicros(formState.defaultCachedUsd)}
              </div>
            </Col>

            <Col xs={24} md={8}>
              <div className="mb-1.5 text-sm font-medium">模型输出</div>
              <InputNumber
                prefix="$"
                suffix="/ 1M"
                min={0}
                precision={6}
                step={0.1}
                value={formState.defaultOutputUsd}
                onChange={(val) =>
                  setFormState((prev) => ({ ...prev, defaultOutputUsd: Number(val ?? 0) }))
                }
                style={{ width: '100%' }}
              />
              <div className="mt-1 text-xs text-[var(--color-text-3)] tabular-nums">
                {previewMicros(formState.defaultOutputUsd)}
              </div>
            </Col>
          </Row>
        </Card>

        {/* 2. 分模型独立定价 */}
        <Card
          title="分模型独立定价（每 100 万 Tokens）"
          extra={
            <Button size="small" icon={<IconPlus />} onClick={addModelOverride}>
              添加模型定价
            </Button>
          }
        >
          {formState.modelOverrides.length === 0 ? (
            <Empty description="暂未配置分模型独立单价，所有对话模型均使用上方默认单价" />
          ) : (
            <Space direction="vertical" size={12} style={{ width: '100%' }}>
              {formState.modelOverrides.map((row) => (
                <Row key={row.key} gutter={[12, 12]} align="center">
                  <Col xs={24} md={7}>
                    <Select
                      showSearch
                      allowCreate
                      placeholder="选择或输入模型"
                      value={row.modelId || undefined}
                      options={modelOptions}
                      onChange={(val) => updateModelRow(row.key, { modelId: String(val ?? '') })}
                      style={{ width: '100%' }}
                    />
                  </Col>
                  <Col xs={8} md={5}>
                    <InputNumber
                      prefix="$"
                      suffix="输入"
                      min={0}
                      precision={6}
                      step={0.1}
                      value={row.inputUsd}
                      onChange={(val) => updateModelRow(row.key, { inputUsd: Number(val ?? 0) })}
                      style={{ width: '100%' }}
                    />
                  </Col>
                  <Col xs={8} md={5}>
                    <InputNumber
                      prefix="$"
                      suffix="缓存"
                      min={0}
                      precision={6}
                      step={0.05}
                      value={row.cachedUsd}
                      onChange={(val) => updateModelRow(row.key, { cachedUsd: Number(val ?? 0) })}
                      style={{ width: '100%' }}
                    />
                  </Col>
                  <Col xs={8} md={5}>
                    <InputNumber
                      prefix="$"
                      suffix="输出"
                      min={0}
                      precision={6}
                      step={0.1}
                      value={row.outputUsd}
                      onChange={(val) => updateModelRow(row.key, { outputUsd: Number(val ?? 0) })}
                      style={{ width: '100%' }}
                    />
                  </Col>
                  <Col xs={24} md={2} className="flex justify-end">
                    <Button
                      size="small"
                      type="text"
                      status="danger"
                      icon={<IconDelete />}
                      onClick={() => removeModelRow(row.key)}
                    />
                  </Col>
                </Row>
              ))}
            </Space>
          )}
        </Card>

        {/* 3. 工具与云桌面单价 */}
        <Card title="联网搜索与云桌面单价">
          <Row gutter={[16, 16]}>
            <Col xs={24} sm={12} lg={6}>
              <div className="mb-1.5 text-sm font-medium">联网默认单价</div>
              <InputNumber
                prefix="$"
                suffix="/ 次"
                min={0}
                precision={6}
                step={0.001}
                value={formState.searchDefaultUsd}
                onChange={(val) =>
                  setFormState((prev) => ({ ...prev, searchDefaultUsd: Number(val ?? 0) }))
                }
                style={{ width: '100%' }}
              />
            </Col>

            <Col xs={24} sm={12} lg={6}>
              <div className="mb-1.5 text-sm font-medium">联网搜索（覆盖）</div>
              <InputNumber
                prefix="$"
                suffix="/ 次"
                min={0}
                precision={6}
                step={0.001}
                placeholder="跟随默认"
                value={formState.searchQueryUsd}
                onChange={(val) =>
                  setFormState((prev) => ({
                    ...prev,
                    searchQueryUsd: val === undefined || val === null ? undefined : Number(val),
                  }))
                }
                style={{ width: '100%' }}
              />
            </Col>

            <Col xs={24} sm={12} lg={6}>
              <div className="mb-1.5 text-sm font-medium">网页抓取（覆盖）</div>
              <InputNumber
                prefix="$"
                suffix="/ 页"
                min={0}
                precision={6}
                step={0.001}
                placeholder="跟随默认"
                value={formState.searchExtractUsd}
                onChange={(val) =>
                  setFormState((prev) => ({
                    ...prev,
                    searchExtractUsd: val === undefined || val === null ? undefined : Number(val),
                  }))
                }
                style={{ width: '100%' }}
              />
            </Col>

            <Col xs={24} sm={12} lg={6}>
              <div className="mb-1.5 text-sm font-medium">云桌面运行时</div>
              <InputNumber
                prefix="$"
                suffix="/ 分钟"
                min={0}
                precision={6}
                step={0.001}
                value={formState.sandboxMinuteUsd}
                onChange={(val) =>
                  setFormState((prev) => ({ ...prev, sandboxMinuteUsd: Number(val ?? 0) }))
                }
                style={{ width: '100%' }}
              />
            </Col>
          </Row>
        </Card>
      </Space>

      <Drawer
        title="价格表历史版本"
        width={540}
        visible={historyOpen}
        footer={null}
        onCancel={() => setHistoryOpen(false)}
      >
        <Table
          rowKey="id"
          size="small"
          columns={historyColumns}
          data={books}
          pagination={false}
        />
      </Drawer>
    </Spin>
  );
}

'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  Card,
  Descriptions,
  Drawer,
  Empty,
  Form,
  Input,
  InputNumber,
  Message,
  Modal,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import {
  IconHistory,
  IconMinus,
  IconPlus,
  IconRefresh,
} from '@arco-design/web-react/icon';
import { useSearchParams } from 'next/navigation';
import { PricingPanel } from '@/features/credits/pricing-panel';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatCreditAccountStatus,
  formatCreditLedgerKind,
  formatDateTime,
  formatUsdMicros,
  usdToMicros,
} from '@/lib/formatters/labels';
import type { CreditAccount, CreditLedgerEntry } from '@/lib/types/admin';

const PAGE_SIZE = 20;
const LEDGER_PAGE_SIZE = 30;

type AdjustMode = 'grant' | 'deduct';

interface AdjustFormValues {
  amountUsd: number;
  reason: string;
}

function generateRequestId(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export function CreditsView() {
  const searchParams = useSearchParams();
  const initialQuery = searchParams.get('q') ?? '';
  const initialStatus = searchParams.get('status') ?? '';
  const initialTab = searchParams.get('tab') === 'pricing' ? 'pricing' : 'accounts';

  const [activeTab, setActiveTab] = useState<string>(initialTab);
  const [items, setItems] = useState<CreditAccount[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [searchDraft, setSearchDraft] = useState(initialQuery);
  const [keyword, setKeyword] = useState(initialQuery);
  const [statusFilter, setStatusFilter] = useState<string>(initialStatus);
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);

  const [target, setTarget] = useState<CreditAccount | null>(null);
  const [mode, setMode] = useState<AdjustMode>('grant');
  const [submitting, setSubmitting] = useState(false);
  const requestIdRef = useRef<string>('');
  const [form] = Form.useForm<AdjustFormValues>();

  const [ledgerAccount, setLedgerAccount] = useState<CreditAccount | null>(null);
  const [ledgerEntries, setLedgerEntries] = useState<CreditLedgerEntry[]>([]);
  const [ledgerLoading, setLedgerLoading] = useState(false);

  useEffect(() => {
    let active = true;
    adminApi
      .listCreditAccounts({
        q: keyword.trim() || undefined,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (!active) return;
        setItems(res.items ?? []);
        setTotal(res.total ?? 0);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载额度账户失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [keyword, page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const handleSearch = useCallback((value: string) => {
    setLoading(true);
    setKeyword(value);
    setPage(1);
  }, []);

  const openAdjust = useCallback(
    (account: CreditAccount, nextMode: AdjustMode) => {
      requestIdRef.current = generateRequestId();
      setTarget(account);
      setMode(nextMode);
      form.resetFields();
      form.setFieldsValue({ amountUsd: 10, reason: '' });
    },
    [form],
  );

  const openLedger = useCallback(async (account: CreditAccount) => {
    setLedgerAccount(account);
    setLedgerEntries([]);
    setLedgerLoading(true);
    try {
      const res = await adminApi.listCreditLedger(account.user_id, {
        limit: LEDGER_PAGE_SIZE,
        offset: 0,
      });
      setLedgerEntries(res.items ?? []);
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '加载余额流水失败');
    } finally {
      setLedgerLoading(false);
    }
  }, []);

  const handleSubmit = useCallback(async () => {
    if (!target) return;
    let values: AdjustFormValues;
    try {
      values = await form.validate();
    } catch {
      return;
    }
    const micros = usdToMicros(values.amountUsd);
    if (micros === null || micros <= 0) {
      Message.error('请输入大于 0 的美元金额（最多 6 位小数）');
      return;
    }
    setSubmitting(true);
    try {
      await adminApi.adjustCredit(target.user_id, {
        delta_usd_micros: mode === 'deduct' ? -micros : micros,
        kind: mode === 'deduct' ? 'adjustment' : 'grant',
        reason: values.reason.trim(),
        request_id: requestIdRef.current || generateRequestId(),
      });
      Message.success(mode === 'deduct' ? '余额已扣减' : '余额已发放');
      setTarget(null);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '调整余额失败');
    } finally {
      setSubmitting(false);
    }
  }, [form, mode, target, triggerReload]);

  const filteredItems = useMemo(() => {
    if (!statusFilter) return items;
    return items.filter((item) => item.status === statusFilter);
  }, [items, statusFilter]);

  const columns: TableColumnProps<CreditAccount>[] = [
    {
      title: '用户',
      dataIndex: 'username',
      render: (_, record) => (
        <div>
          <div className="font-medium">{record.username || '未命名用户'}</div>
          <div className="text-xs text-[var(--color-text-3)]">{record.email || '—'}</div>
        </div>
      ),
    },
    {
      title: '可用余额',
      dataIndex: 'available_usd_micros',
      width: 150,
      render: (value: number) => (
        <span className={`tabular-nums ${value < 0 ? 'text-[rgb(var(--red-6))]' : ''}`}>
          {formatUsdMicros(value)}
        </span>
      ),
    },
    {
      title: '余额 / 预占',
      width: 210,
      render: (_, record) => (
        <span className="tabular-nums">
          {formatUsdMicros(record.balance_usd_micros)} / {formatUsdMicros(record.reserved_usd_micros)}
        </span>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (status: CreditAccount['status'], record) => {
        const meta = formatCreditAccountStatus(status, record.frozen_reason);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 180,
      render: (value: string) => <span className="tabular-nums">{formatDateTime(value)}</span>,
    },
    {
      title: '操作',
      width: 272,
      fixed: 'right',
      render: (_, record) => (
        <Space size={6}>
          <Button size="small" icon={<IconPlus />} onClick={() => openAdjust(record, 'grant')}>
            发放
          </Button>
          <Button
            size="small"
            status="danger"
            icon={<IconMinus />}
            onClick={() => openAdjust(record, 'deduct')}
          >
            扣减
          </Button>
          <Button size="small" icon={<IconHistory />} onClick={() => void openLedger(record)}>
            流水
          </Button>
        </Space>
      ),
    },
  ];

  const ledgerColumns: TableColumnProps<CreditLedgerEntry>[] = [
    {
      title: '时间',
      dataIndex: 'created_at',
      width: 170,
      render: (value: string) => <span className="tabular-nums">{formatDateTime(value)}</span>,
    },
    {
      title: '类型',
      dataIndex: 'kind',
      width: 100,
      render: (kind: string) => {
        const meta = formatCreditLedgerKind(kind);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '变动金额',
      dataIndex: 'delta_usd_micros',
      width: 130,
      render: (value: number) => (
        <span
          className={`tabular-nums font-medium ${
            value > 0 ? 'text-[rgb(var(--green-6))]' : 'text-[rgb(var(--red-6))]'
          }`}
        >
          {formatUsdMicros(value, { signed: true })}
        </span>
      ),
    },
    {
      title: '变动后余额',
      dataIndex: 'balance_after_usd_micros',
      width: 130,
      render: (value: number) => (
        <span className="tabular-nums">{formatUsdMicros(value)}</span>
      ),
    },
    {
      title: '备注',
      dataIndex: 'reason',
      render: (value: string) => value || '—',
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">额度与定价</h1>
        {activeTab === 'accounts' ? (
          <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
            刷新
          </Button>
        ) : null}
      </div>

      <Tabs activeTab={activeTab} onChange={setActiveTab} type="rounded">
        <Tabs.TabPane key="accounts" title="用户账户余额">
          <Card>
            <div className="mb-4 flex flex-wrap items-center gap-3">
              <Input.Search
                allowClear
                searchButton
                placeholder="搜索账号或邮箱"
                value={searchDraft}
                onChange={(val) => {
                  setSearchDraft(val);
                  if (val === '') {
                    handleSearch('');
                  }
                }}
                onSearch={(val) => handleSearch(val)}
                style={{ width: 280 }}
              />
              <Select
                allowClear
                placeholder="账户状态"
                value={statusFilter || undefined}
                onChange={(val) => setStatusFilter(val ?? '')}
                style={{ width: 140 }}
                options={[
                  { value: 'active', label: '正常' },
                  { value: 'frozen', label: '已冻结' },
                ]}
              />
            </div>

            <Table
              rowKey="user_id"
              loading={loading}
              columns={columns}
              data={filteredItems}
              pagination={{
                current: page,
                pageSize: PAGE_SIZE,
                total: statusFilter ? filteredItems.length : total,
                showTotal: true,
                onChange: (next) => {
                  setLoading(true);
                  setPage(next);
                },
              }}
              scroll={{ x: 'max(100%, 1060px)' }}
            />
          </Card>
        </Tabs.TabPane>

        <Tabs.TabPane key="pricing" title="操作定价配置">
          <PricingPanel />
        </Tabs.TabPane>
      </Tabs>

      <Modal
        title={mode === 'deduct' ? '扣减余额' : '发放余额'}
        visible={target !== null}
        onCancel={() => setTarget(null)}
        onOk={() => void handleSubmit()}
        confirmLoading={submitting}
        okButtonProps={mode === 'deduct' ? { status: 'danger' } : undefined}
        okText={mode === 'deduct' ? '确认扣减' : '确认发放'}
        cancelText="取消"
      >
        {target ? (
          <Descriptions
            column={3}
            size="small"
            className="mb-4"
            data={[
              { label: '用户', value: target.username || target.email || '平台用户' },
              {
                label: '当前可用',
                value: (
                  <span className="tabular-nums">
                    {formatUsdMicros(target.available_usd_micros)}
                  </span>
                ),
              },
              {
                label: '账户状态',
                value: (() => {
                  const meta = formatCreditAccountStatus(target.status, target.frozen_reason);
                  return <Tag color={meta.color}>{meta.label}</Tag>;
                })(),
              },
            ]}
          />
        ) : null}

        <Form form={form} layout="vertical" autoComplete="off">
          <Form.Item
            label={mode === 'deduct' ? '扣减金额（USD）' : '发放金额（USD）'}
            field="amountUsd"
            rules={[
              { required: true, message: '请输入金额' },
              {
                validator: (val, cb) => {
                  const m = usdToMicros(val);
                  if (m === null || m <= 0) {
                    cb('请输入大于 0 的美元金额（最多 6 位小数）');
                    return;
                  }
                  cb();
                },
              },
            ]}
          >
            <InputNumber
              prefix="$"
              min={0.000001}
              precision={6}
              step={0.5}
              placeholder="如 10 或 0.5"
              style={{ width: '100%' }}
            />
          </Form.Item>

          <Form.Item
            label="备注"
            field="reason"
            rules={[{ required: true, message: '请填写调整原因' }]}
          >
            <Input placeholder={mode === 'deduct' ? '如：误发冲正' : '如：内测体验金'} />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title={
          ledgerAccount
            ? `余额流水 · ${ledgerAccount.username || ledgerAccount.email || '平台用户'}`
            : '余额流水'
        }
        width={680}
        visible={ledgerAccount !== null}
        footer={null}
        onCancel={() => setLedgerAccount(null)}
      >
        {ledgerAccount ? (
          <Descriptions
            column={3}
            size="small"
            className="mb-4"
            data={[
              {
                label: '当前余额',
                value: (
                  <span className="tabular-nums">
                    {formatUsdMicros(ledgerAccount.balance_usd_micros)}
                  </span>
                ),
              },
              {
                label: '预占金额',
                value: (
                  <span className="tabular-nums">
                    {formatUsdMicros(ledgerAccount.reserved_usd_micros)}
                  </span>
                ),
              },
              {
                label: '当前可用',
                value: (
                  <span className="tabular-nums">
                    {formatUsdMicros(ledgerAccount.available_usd_micros)}
                  </span>
                ),
              },
            ]}
          />
        ) : null}

        {ledgerEntries.length === 0 && !ledgerLoading ? (
          <Empty description="暂无余额变动记录" />
        ) : (
          <Table
            rowKey="id"
            loading={ledgerLoading}
            columns={ledgerColumns}
            data={ledgerEntries}
            pagination={false}
            size="small"
            scroll={{ x: 'max(100%, 620px)' }}
          />
        )}
      </Drawer>
    </div>
  );
}

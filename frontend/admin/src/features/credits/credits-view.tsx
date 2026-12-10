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
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatCreditAccountStatus,
  formatCreditLedgerKind,
  formatDateTime,
  formatNumber,
} from '@/lib/formatters/labels';
import type { CreditAccount, CreditLedgerEntry } from '@/lib/types/admin';

const PAGE_SIZE = 20;
const LEDGER_PAGE_SIZE = 30;

type AdjustMode = 'grant' | 'deduct';

interface AdjustFormValues {
  amount: number;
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
      form.setFieldsValue({ amount: 100, reason: '' });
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
      Message.error(err instanceof ApiError ? err.message : '加载额度流水失败');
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
    const cleanAmount = Math.trunc(values.amount);
    if (!Number.isInteger(cleanAmount) || cleanAmount <= 0) {
      Message.error('请输入正整数额度');
      return;
    }
    setSubmitting(true);
    try {
      await adminApi.adjustCredit(target.user_id, {
        delta: mode === 'deduct' ? -cleanAmount : cleanAmount,
        kind: mode === 'deduct' ? 'adjustment' : 'grant',
        reason: values.reason.trim(),
        request_id: requestIdRef.current || generateRequestId(),
      });
      Message.success(mode === 'deduct' ? '额度已扣减' : '额度已发放');
      setTarget(null);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '调整额度失败');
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
      title: '可用额度',
      dataIndex: 'available',
      width: 140,
      render: (value: number) => (
        <span className={`tabular-nums ${value < 0 ? 'text-[rgb(var(--red-6))]' : ''}`}>
          {formatNumber(value)}
        </span>
      ),
    },
    {
      title: '余额 / 预占',
      width: 180,
      render: (_, record) => (
        <span className="tabular-nums">
          {formatNumber(record.balance)} / {formatNumber(record.reserved)}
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
      width: 165,
      render: (val: string) => <span className="tabular-nums">{formatDateTime(val)}</span>,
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
      title: '变动额度',
      dataIndex: 'delta',
      width: 110,
      render: (delta: number) => (
        <span
          className={`tabular-nums font-medium ${
            delta > 0 ? 'text-[rgb(var(--green-6))]' : 'text-[rgb(var(--red-6))]'
          }`}
        >
          {delta > 0 ? `+${formatNumber(delta)}` : formatNumber(delta)}
        </span>
      ),
    },
    {
      title: '变动后余额',
      dataIndex: 'balance_after',
      width: 110,
      render: (val: number) => <span className="tabular-nums">{formatNumber(val)}</span>,
    },
    {
      title: '原因',
      dataIndex: 'reason',
      render: (val: string) => val || '—',
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">额度管理</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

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

      <Modal
        title={mode === 'deduct' ? '扣减额度' : '发放额度'}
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
                value: <span className="tabular-nums">{formatNumber(target.available)}</span>,
              },
              {
                label: '余额 / 预占',
                value: (
                  <span className="tabular-nums">
                    {formatNumber(target.balance)} / {formatNumber(target.reserved)}
                  </span>
                ),
              },
            ]}
          />
        ) : null}

        {mode === 'deduct' ? (
          <p className="mb-4 mt-0 text-sm text-[rgb(var(--red-6))]">
            扣减后将立即减少该用户的可用额度，若余额不足可能导致进行中对话或后续任务受限。
          </p>
        ) : null}

        <Form form={form} layout="vertical">
          <Form.Item
            field="amount"
            label="额度数量"
            rules={[
              { required: true, message: '请输入额度数量' },
              { type: 'number', min: 1, message: '请输入大于 0 的正整数' },
            ]}
          >
            <InputNumber min={1} precision={0} placeholder="输入正整数" style={{ width: '100%' }} />
          </Form.Item>

          <Form.Item
            field="reason"
            label="调整原因"
            rules={[{ required: true, message: '请填写调整原因' }]}
          >
            <Input.TextArea
              placeholder={mode === 'deduct' ? '例如：回收误发放额度' : '例如：内测额度发放'}
              autoSize={{ minRows: 3, maxRows: 5 }}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title={
          ledgerAccount
            ? `额度流水 · ${ledgerAccount.username || ledgerAccount.email || '平台用户'}`
            : '额度流水'
        }
        visible={ledgerAccount !== null}
        width={680}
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
                label: '可用额度',
                value: <span className="tabular-nums">{formatNumber(ledgerAccount.available)}</span>,
              },
              {
                label: '账户余额',
                value: <span className="tabular-nums">{formatNumber(ledgerAccount.balance)}</span>,
              },
              {
                label: '状态',
                value: (() => {
                  const meta = formatCreditAccountStatus(
                    ledgerAccount.status,
                    ledgerAccount.frozen_reason,
                  );
                  return <Tag color={meta.color}>{meta.label}</Tag>;
                })(),
              },
            ]}
          />
        ) : null}

        {!ledgerLoading && ledgerEntries.length === 0 ? (
          <Empty description="暂无额度变动记录" />
        ) : (
          <Table
            rowKey="id"
            loading={ledgerLoading}
            columns={ledgerColumns}
            data={ledgerEntries}
            pagination={false}
            size="small"
            scroll={{ x: 'max(100%, 600px)' }}
          />
        )}
      </Drawer>
    </div>
  );
}

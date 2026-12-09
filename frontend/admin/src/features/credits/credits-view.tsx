'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  Input,
  InputNumber,
  Message,
  Modal,
  Space,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconMinus, IconPlus, IconRefresh, IconSearch } from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatDateTime, formatNumber } from '@/lib/formatters/labels';
import type { CreditAccount } from '@/lib/types/admin';

const PAGE_SIZE = 20;

type AdjustMode = 'grant' | 'deduct';

export function CreditsView() {
  const [items, setItems] = useState<CreditAccount[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [keyword, setKeyword] = useState('');
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);

  const [target, setTarget] = useState<CreditAccount | null>(null);
  const [mode, setMode] = useState<AdjustMode>('grant');
  const [amount, setAmount] = useState<number>(100);
  const [reason, setReason] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    let active = true;
    setLoading(true);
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

  const handleRefresh = useCallback(() => {
    setReloadTick((n) => n + 1);
  }, []);

  const openAdjust = useCallback((account: CreditAccount, nextMode: AdjustMode) => {
    setTarget(account);
    setMode(nextMode);
    setAmount(100);
    setReason('');
  }, []);

  const handleSubmit = useCallback(async () => {
    if (!target) return;
    if (!Number.isInteger(amount) || amount <= 0) {
      Message.error('请输入正整数额度');
      return;
    }
    if (!reason.trim()) {
      Message.error('请填写调整原因');
      return;
    }
    setSubmitting(true);
    try {
      await adminApi.adjustCredit(target.user_id, {
        delta: mode === 'deduct' ? -amount : amount,
        kind: mode === 'deduct' ? 'adjustment' : 'grant',
        reason: reason.trim(),
        request_id:
          typeof crypto !== 'undefined' && 'randomUUID' in crypto
            ? crypto.randomUUID()
            : `${Date.now()}-${Math.random()}`,
      });
      Message.success(mode === 'deduct' ? '额度已扣减' : '额度已发放');
      setTarget(null);
      handleRefresh();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '调整额度失败');
    } finally {
      setSubmitting(false);
    }
  }, [amount, handleRefresh, mode, reason, target]);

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
        <span className={value < 0 ? 'text-[rgb(var(--red-6))]' : ''}>
          {formatNumber(value)}
        </span>
      ),
    },
    {
      title: '余额 / 冻结',
      width: 180,
      render: (_, record) => (
        <span>
          {formatNumber(record.balance)} / {formatNumber(record.reserved)}
        </span>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (status: CreditAccount['status'], record) =>
        status === 'frozen' ? (
          <Tag color="red">{record.frozen_reason === 'overdraft' ? '透支冻结' : '已冻结'}</Tag>
        ) : (
          <Tag color="green">正常</Tag>
        ),
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 180,
      render: (value: string) => formatDateTime(value),
    },
    {
      title: '操作',
      width: 190,
      fixed: 'right',
      render: (_, record) => (
        <Space>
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
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">额度管理</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={handleRefresh}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="mb-4 flex flex-wrap items-center gap-3">
          <Input
            allowClear
            prefix={<IconSearch />}
            placeholder="搜索账号或邮箱"
            value={keyword}
            onChange={(value) => {
              setKeyword(value);
              setPage(1);
            }}
            style={{ width: 280 }}
          />
        </div>

        <Table
          rowKey="user_id"
          loading={loading}
          columns={columns}
          data={items}
          pagination={{
            current: page,
            pageSize: PAGE_SIZE,
            total,
            showTotal: true,
            onChange: (next) => setPage(next),
          }}
          scroll={{ x: 1100 }}
        />
      </Card>

      <Modal
        title={mode === 'deduct' ? '扣减额度' : '发放额度'}
        visible={target !== null}
        onCancel={() => setTarget(null)}
        onOk={() => void handleSubmit()}
        confirmLoading={submitting}
        okText="确认"
        cancelText="取消"
      >
        <div className="mb-4 text-sm text-[var(--color-text-2)]">
          {target?.username || target?.email || '当前用户'}
        </div>
        <Space direction="vertical" size={16} style={{ width: '100%' }}>
          <div>
            <div className="mb-2 text-sm">额度数量</div>
            <InputNumber
              min={1}
              precision={0}
              value={amount}
              onChange={(value) => setAmount(typeof value === 'number' ? value : Number(value) || 0)}
              style={{ width: '100%' }}
            />
          </div>
          <div>
            <div className="mb-2 text-sm">调整原因</div>
            <Input.TextArea
              value={reason}
              onChange={setReason}
              placeholder={mode === 'deduct' ? '例如：回收误发放额度' : '例如：内测额度'}
              autoSize={{ minRows: 3, maxRows: 5 }}
            />
          </div>
        </Space>
      </Modal>
    </div>
  );
}

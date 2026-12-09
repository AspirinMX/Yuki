'use client';

import { useCallback, useEffect, useState } from 'react';
import { Button, Card, Message, Table, Tag } from '@arco-design/web-react';
import { IconRefresh } from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import type { AdminDesktop } from '@/lib/types/admin';

const STATUS_META: Record<string, { label: string; color: string }> = {
  running: { label: '运行中', color: 'green' },
  paused: { label: '已暂停', color: 'orange' },
  creating: { label: '创建中', color: 'blue' },
  initializing: { label: '初始化', color: 'blue' },
  resuming: { label: '恢复中', color: 'blue' },
  pausing: { label: '暂停中', color: 'orange' },
  destroying: { label: '销毁中', color: 'red' },
  destroyed: { label: '已销毁', color: 'gray' },
  failed: { label: '异常', color: 'red' },
  cold: { label: '未创建', color: 'gray' },
};

function formatTime(value?: string | null) {
  if (!value) return '-';
  return new Date(value).toLocaleString('zh-CN');
}

export function DesktopsView() {
  const [items, setItems] = useState<AdminDesktop[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    let active = true;
    adminApi
      .listDesktops({ limit: 100, offset: 0 })
      .then((res) => {
        if (!active) return;
        setItems(res.items);
        setTotal(res.total);
      })
      .catch((err) => {
        if (active) Message.error(err instanceof ApiError ? err.message : '加载桌面列表失败');
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [reloadTick]);

  const load = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const columns = [
    {
      title: '用户',
      dataIndex: 'user_display',
      render: (_: string, row: AdminDesktop) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">{row.user_display}</span>
          <span className="text-xs text-[var(--color-text-3)]">@{row.username}</span>
        </div>
      ),
    },
    { title: '助手', dataIndex: 'assistant_name' },
    {
      title: '状态',
      dataIndex: 'status',
      render: (status: string) => {
        const meta = STATUS_META[status] ?? { label: status, color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    { title: '模板', dataIndex: 'template_id' },
    { title: '最近启动', dataIndex: 'last_started_at', render: formatTime },
    { title: '最近备份', dataIndex: 'last_backup_at', render: formatTime },
    {
      title: '异常',
      dataIndex: 'error_message',
      render: (message: string) => message || '-',
    },
  ];

  return (
    <Card
      title={`桌面实例（${total}）`}
      extra={
        <Button icon={<IconRefresh />} loading={loading} onClick={load}>
          刷新
        </Button>
      }
    >
      <Table
        rowKey={(row) => `${row.username}-${row.assistant_name}`}
        columns={columns}
        data={items}
        loading={loading}
        pagination={false}
        scroll={{ x: 1000 }}
      />
    </Card>
  );
}

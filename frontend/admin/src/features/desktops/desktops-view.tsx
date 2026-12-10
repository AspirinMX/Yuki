'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Descriptions,
  Drawer,
  Input,
  Message,
  Select,
  Space,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconEye, IconRefresh } from '@arco-design/web-react/icon';
import { DiagnosticSection } from '@/components/common/diagnostic-section';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  DESKTOP_STATUS_META,
  formatDateTime,
  formatDesktopStatus,
} from '@/lib/formatters/labels';
import type { AdminDesktop } from '@/lib/types/admin';

const PAGE_SIZE = 20;

const STATUS_OPTIONS = Object.entries(DESKTOP_STATUS_META).map(([value, meta]) => ({
  value,
  label: meta.label,
}));

export function DesktopsView() {
  const [items, setItems] = useState<AdminDesktop[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [searchDraft, setSearchDraft] = useState('');
  const [keyword, setKeyword] = useState('');
  const [statusFilter, setStatusFilter] = useState<string>('');
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);
  const [detailTarget, setDetailTarget] = useState<AdminDesktop | null>(null);

  useEffect(() => {
    let active = true;
    adminApi
      .listDesktops({ limit: PAGE_SIZE, offset: (page - 1) * PAGE_SIZE })
      .then((res) => {
        if (!active) return;
        setItems(res.items ?? []);
        setTotal(res.total ?? 0);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载桌面实例失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const filteredItems = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return items.filter((row) => {
      if (statusFilter && row.status !== statusFilter) return false;
      if (!q) return true;
      return (
        row.user_display.toLowerCase().includes(q) ||
        row.username.toLowerCase().includes(q) ||
        row.assistant_name.toLowerCase().includes(q)
      );
    });
  }, [items, keyword, statusFilter]);

  const columns: TableColumnProps<AdminDesktop>[] = [
    {
      title: '用户',
      dataIndex: 'user_display',
      render: (_, row) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">{row.user_display}</span>
          <span className="text-xs text-[var(--color-text-3)]">@{row.username}</span>
        </div>
      ),
    },
    { title: '助手', dataIndex: 'assistant_name' },
    {
      title: '运行状态',
      dataIndex: 'status',
      width: 120,
      render: (status: string) => {
        const meta = formatDesktopStatus(status);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '健康状态',
      width: 110,
      render: (_, row) =>
        row.error_message ? (
          <Tag color="red">存在异常</Tag>
        ) : (
          <Tag color="green">正常</Tag>
        ),
    },
    {
      title: '最近启动',
      dataIndex: 'last_started_at',
      width: 175,
      render: (val?: string | null) => <span className="tabular-nums">{formatDateTime(val)}</span>,
    },
    {
      title: '最近备份',
      dataIndex: 'last_backup_at',
      width: 175,
      render: (val?: string | null) => <span className="tabular-nums">{formatDateTime(val)}</span>,
    },
    {
      title: '操作',
      width: 100,
      fixed: 'right',
      render: (_, row) => (
        <Button size="small" icon={<IconEye />} onClick={() => setDetailTarget(row)}>
          详情
        </Button>
      ),
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">桌面实例</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="mb-4 flex flex-wrap items-center gap-3">
          <Input.Search
            allowClear
            searchButton
            placeholder="搜索用户或助手名称"
            value={searchDraft}
            onChange={(val) => {
              setSearchDraft(val);
              if (val === '') setKeyword('');
            }}
            onSearch={(val) => setKeyword(val)}
            style={{ width: 260 }}
          />
          <Select
            allowClear
            placeholder="运行状态"
            value={statusFilter || undefined}
            onChange={(val) => setStatusFilter(val ?? '')}
            options={STATUS_OPTIONS}
            style={{ width: 150 }}
          />
        </div>

        <Table
          rowKey={(row) => `${row.username}:${row.assistant_name}:${row.created_at}`}
          columns={columns}
          data={filteredItems}
          loading={loading}
          pagination={{
            current: page,
            pageSize: PAGE_SIZE,
            total: keyword.trim() || statusFilter ? filteredItems.length : total,
            showTotal: true,
            onChange: (next) => {
              setLoading(true);
              setPage(next);
            },
          }}
          scroll={{ x: 'max(100%, 960px)' }}
        />
      </Card>

      <Drawer
        title={detailTarget ? `桌面实例详情 · ${detailTarget.assistant_name}` : '桌面实例详情'}
        visible={detailTarget !== null}
        width={540}
        footer={null}
        onCancel={() => setDetailTarget(null)}
      >
        {detailTarget ? (
          <Space direction="vertical" size={16} style={{ width: '100%' }}>
            <Descriptions
              column={1}
              border
              data={[
                {
                  label: '所属用户',
                  value: `${detailTarget.user_display} (@${detailTarget.username})`,
                },
                { label: '关联助手', value: detailTarget.assistant_name },
                {
                  label: '运行状态',
                  value: (() => {
                    const meta = formatDesktopStatus(detailTarget.status);
                    return <Tag color={meta.color}>{meta.label}</Tag>;
                  })(),
                },
                { label: '创建时间', value: formatDateTime(detailTarget.created_at) },
                { label: '最近启动', value: formatDateTime(detailTarget.last_started_at) },
                { label: '最近暂停', value: formatDateTime(detailTarget.paused_at) },
                { label: '最近备份', value: formatDateTime(detailTarget.last_backup_at) },
              ]}
            />

            <DiagnosticSection
              items={[
                { label: '桌面镜像模板', value: detailTarget.template_id },
                { label: '最近异常信息', value: detailTarget.error_message || '无' },
              ]}
            />
          </Space>
        ) : null}
      </Drawer>
    </div>
  );
}

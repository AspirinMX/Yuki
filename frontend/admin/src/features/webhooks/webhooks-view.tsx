'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  Descriptions,
  Drawer,
  Input,
  Message,
  Modal,
  Select,
  Space,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import {
  IconCheckCircle,
  IconDelete,
  IconEye,
  IconRefresh,
  IconStop,
} from '@arco-design/web-react/icon';
import { DiagnosticSection } from '@/components/common/diagnostic-section';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatDateTime,
  formatWebhookDeliveryStatus,
  formatWebhookState,
} from '@/lib/formatters/labels';
import type { AdminWebhook } from '@/lib/types/admin';

const PAGE_SIZE = 20;

const STATUS_OPTIONS = [
  { value: 'active', label: '生效中' },
  { value: 'disabled', label: '用户已停用' },
  { value: 'admin_disabled', label: '管理员停用' },
];

export function WebhooksView() {
  const [items, setItems] = useState<AdminWebhook[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [searchDraft, setSearchDraft] = useState('');
  const [keyword, setKeyword] = useState('');
  const [statusFilter, setStatusFilter] = useState<string>('');
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);
  const [mutatingId, setMutatingId] = useState<string | null>(null);
  const [detailTarget, setDetailTarget] = useState<AdminWebhook | null>(null);

  useEffect(() => {
    let active = true;
    adminApi
      .listWebhooks({
        q: keyword || undefined,
        status: statusFilter || undefined,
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
          Message.error(err instanceof ApiError ? err.message : '加载 Webhook 列表失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [keyword, statusFilter, page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const handleToggleSuspend = (row: AdminWebhook) => {
    const nextDisabled = !row.disabled_by_admin;
    Modal.confirm({
      title: nextDisabled ? `停用 Webhook · ${row.name}` : `恢复 Webhook · ${row.name}`,
      content: nextDisabled
        ? '停用后外部入站请求将被立即拒绝，不再触发对应助手运行，可随时恢复。'
        : '恢复后若用户侧处于开启状态，该入口将重新接收外部事件。',
      okText: nextDisabled ? '确认停用' : '确认恢复',
      okButtonProps: nextDisabled ? { status: 'danger' } : undefined,
      onOk: async () => {
        setMutatingId(row.id);
        try {
          const updated = await adminApi.updateWebhook(row.id, {
            disabled_by_admin: nextDisabled,
          });
          setItems((prev) => prev.map((item) => (item.id === row.id ? updated : item)));
          if (detailTarget?.id === row.id) {
            setDetailTarget(updated);
          }
          Message.success(nextDisabled ? '已停用该 Webhook' : '已恢复该 Webhook');
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '更新状态失败');
        } finally {
          setMutatingId(null);
        }
      },
    });
  };

  const handleDelete = (row: AdminWebhook) => {
    Modal.confirm({
      title: `删除 Webhook · ${row.name}`,
      content: '删除后该入站地址将永久失效且不可恢复，外部调用将直接失败。',
      okText: '确认删除',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        setMutatingId(row.id);
        try {
          await adminApi.deleteWebhook(row.id);
          if (detailTarget?.id === row.id) {
            setDetailTarget(null);
          }
          Message.success('已删除该 Webhook');
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '删除失败');
        } finally {
          setMutatingId(null);
        }
      },
    });
  };

  const columns: TableColumnProps<AdminWebhook>[] = [
    {
      title: '名称',
      dataIndex: 'name',
      width: 190,
      render: (_, row) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">{row.name}</span>
          {row.description ? (
            <span className="truncate text-xs text-[var(--color-text-3)]" style={{ maxWidth: 170 }}>
              {row.description}
            </span>
          ) : null}
        </div>
      ),
    },
    {
      title: '所属用户',
      dataIndex: 'user_display_name',
      width: 180,
      render: (_, row) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">
            {row.user_display_name || row.username}
          </span>
          <span className="text-xs text-[var(--color-text-3)]">{row.user_email}</span>
        </div>
      ),
    },
    {
      title: '所属助手',
      dataIndex: 'assistant_name',
      width: 150,
    },
    {
      title: '状态',
      width: 120,
      render: (_, row) => {
        const meta = formatWebhookState(row.enabled, row.disabled_by_admin);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '触发次数',
      dataIndex: 'trigger_count',
      width: 100,
      render: (val: number) => <span className="tabular-nums">{val ?? 0} 次</span>,
    },
    {
      title: '最近投递',
      width: 110,
      render: (_, row) => {
        const meta = formatWebhookDeliveryStatus(row.last_status);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '最近触发时间',
      dataIndex: 'last_triggered_at',
      width: 175,
      render: (val?: string | null) => <span className="tabular-nums">{formatDateTime(val)}</span>,
    },
    {
      title: '操作',
      width: 260,
      fixed: 'right',
      render: (_, row) => (
        <Space size={6}>
          <Button size="small" icon={<IconEye />} onClick={() => setDetailTarget(row)}>
            详情
          </Button>
          <Button
            size="small"
            status={row.disabled_by_admin ? 'success' : 'warning'}
            icon={row.disabled_by_admin ? <IconCheckCircle /> : <IconStop />}
            loading={mutatingId === row.id}
            onClick={() => handleToggleSuspend(row)}
          >
            {row.disabled_by_admin ? '恢复' : '停用'}
          </Button>
          <Button
            size="small"
            status="danger"
            icon={<IconDelete />}
            loading={mutatingId === row.id}
            onClick={() => handleDelete(row)}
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
        <h1 className="admin-page-title">Webhook 管理</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="mb-4 flex flex-wrap items-center gap-3">
          <Input.Search
            allowClear
            searchButton
            placeholder="搜索名称、助手或用户"
            value={searchDraft}
            onChange={(val) => {
              setSearchDraft(val);
              if (val === '') {
                setKeyword('');
                setPage(1);
                setLoading(true);
              }
            }}
            onSearch={(val) => {
              setKeyword(val.trim());
              setPage(1);
              setLoading(true);
            }}
            style={{ width: 260 }}
          />
          <Select
            allowClear
            placeholder="启用状态"
            value={statusFilter || undefined}
            onChange={(val) => {
              setStatusFilter(val ?? '');
              setPage(1);
              setLoading(true);
            }}
            options={STATUS_OPTIONS}
            style={{ width: 150 }}
          />
        </div>

        <Table
          rowKey="id"
          columns={columns}
          data={items}
          loading={loading}
          scroll={{ x: 'max(100%, 1200px)' }}
          pagination={{
            current: page,
            pageSize: PAGE_SIZE,
            total,
            showTotal: true,
            onChange: (nextPage) => {
              setPage(nextPage);
              setLoading(true);
            },
          }}
        />
      </Card>

      <Drawer
        title={detailTarget ? `Webhook 详情 · ${detailTarget.name}` : 'Webhook 详情'}
        width={520}
        visible={!!detailTarget}
        footer={null}
        onCancel={() => setDetailTarget(null)}
      >
        {detailTarget ? (
          <Space direction="vertical" size={16} style={{ width: '100%' }}>
            <Descriptions
              column={1}
              border
              data={[
                { label: '名称', value: detailTarget.name },
                {
                  label: '所属用户',
                  value: `${detailTarget.user_display_name || detailTarget.username}（${detailTarget.user_email}）`,
                },
                { label: '所属助手', value: detailTarget.assistant_name },
                {
                  label: '当前状态',
                  value: (() => {
                    const meta = formatWebhookState(
                      detailTarget.enabled,
                      detailTarget.disabled_by_admin,
                    );
                    return <Tag color={meta.color}>{meta.label}</Tag>;
                  })(),
                },
                {
                  label: '用户侧开关',
                  value: detailTarget.enabled ? '已开启' : '已关闭',
                },
                {
                  label: '累计触发',
                  value: `${detailTarget.trigger_count} 次`,
                },
                {
                  label: '最近投递状态',
                  value: (() => {
                    const meta = formatWebhookDeliveryStatus(detailTarget.last_status);
                    return <Tag color={meta.color}>{meta.label}</Tag>;
                  })(),
                },
                {
                  label: '最近触发时间',
                  value: formatDateTime(detailTarget.last_triggered_at),
                },
                {
                  label: '处理提示词',
                  value: detailTarget.description || '未设置',
                },
                ...(detailTarget.last_error
                  ? [{ label: '最近异常信息', value: detailTarget.last_error }]
                  : []),
                {
                  label: '创建时间',
                  value: formatDateTime(detailTarget.created_at),
                },
              ]}
            />

            <DiagnosticSection
              items={[
                { label: 'Webhook 编号', value: detailTarget.id },
                { label: '凭证前缀', value: detailTarget.token_prefix ? `${detailTarget.token_prefix}…` : '—' },
                { label: '用户编号', value: detailTarget.user_id },
                { label: '助手编号', value: detailTarget.assistant_id },
              ]}
            />
          </Space>
        ) : null}
      </Drawer>
    </div>
  );
}

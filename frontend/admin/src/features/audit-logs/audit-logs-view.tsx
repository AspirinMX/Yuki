'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  DatePicker,
  Descriptions,
  Drawer,
  Message,
  Select,
  Space,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconRefresh } from '@arco-design/web-react/icon';
import { DiagnosticSection } from '@/components/common/diagnostic-section';
import { UserSelect } from '@/components/common/user-select';
import { useUserDirectory } from '@/hooks/use-user-directory';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  ACTOR_TYPE_LABEL,
  AUDIT_ACTION_OPTIONS,
  AUDIT_OUTCOME_META,
  AUDIT_SEVERITY_META,
  formatAuditAction,
  formatAuditSummary,
  formatDateTime,
  formatResourceType,
} from '@/lib/formatters/labels';
import type { AuditEvent } from '@/lib/types/admin';

const PAGE_SIZE = 30;

const SEVERITY_OPTIONS = [
  { value: '', label: '全部级别' },
  { value: 'info', label: '常规' },
  { value: 'warn', label: '提醒' },
  { value: 'high', label: '高危' },
  { value: 'critical', label: '严重' },
];

const OUTCOME_OPTIONS = [
  { value: '', label: '全部结果' },
  { value: 'success', label: '成功' },
  { value: 'denied', label: '已拒绝' },
  { value: 'failure', label: '失败' },
];

function toSafeIso(value?: string): string | undefined {
  if (!value) return undefined;
  const normalized = value.includes('T') ? value : value.replace(' ', 'T');
  const d = new Date(normalized);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

export function AuditLogsView() {
  const { resolveUser } = useUserDirectory();
  const [items, setItems] = useState<AuditEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [page, setPage] = useState(1);
  const [reloadTick, setReloadTick] = useState(0);

  const [actorId, setActorId] = useState<string | undefined>(undefined);
  const [action, setAction] = useState('');
  const [severity, setSeverity] = useState('');
  const [outcome, setOutcome] = useState('');
  const [dateRange, setDateRange] = useState<string[] | undefined>(undefined);

  const [activeEvent, setActiveEvent] = useState<AuditEvent | null>(null);

  useEffect(() => {
    let active = true;
    const from = toSafeIso(dateRange?.[0]);
    const to = toSafeIso(dateRange?.[1]);
    adminApi
      .listAuditLogs({
        actor_id: actorId || undefined,
        action: action || undefined,
        severity: severity || undefined,
        outcome: outcome || undefined,
        from,
        to,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (active) setItems(res.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载安全审计日志失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [actorId, action, severity, outcome, dateRange, page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const handleReset = () => {
    setLoading(true);
    setActorId(undefined);
    setAction('');
    setSeverity('');
    setOutcome('');
    setDateRange(undefined);
    setPage(1);
  };

  const renderActor = (event: AuditEvent) => {
    if (event.actor_id) {
      const fallback = ACTOR_TYPE_LABEL[event.actor_type] ?? '系统';
      return resolveUser(event.actor_id, fallback);
    }
    return ACTOR_TYPE_LABEL[event.actor_type] ?? '系统';
  };

  const columns: TableColumnProps<AuditEvent>[] = [
    {
      title: '时间',
      dataIndex: 'ts',
      width: 180,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '操作人',
      width: 180,
      render: (_, record) => renderActor(record),
    },
    {
      title: '操作内容',
      width: 260,
      render: (_, record) => formatAuditSummary(record.action, record.metadata),
    },
    {
      title: '涉及对象',
      width: 180,
      render: (_, record) => {
        const resLabel = formatResourceType(record.resource_type);
        if (record.target_user_id) {
          return `${resLabel} · ${resolveUser(record.target_user_id)}`;
        }
        return resLabel;
      },
    },
    {
      title: '级别',
      dataIndex: 'severity',
      width: 90,
      render: (val: string) => {
        const meta = AUDIT_SEVERITY_META[val] ?? { label: '常规', color: 'arcoblue' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '结果',
      dataIndex: 'outcome',
      width: 90,
      render: (val: string) => {
        const meta = AUDIT_OUTCOME_META[val] ?? { label: '成功', color: 'green' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '来源 IP',
      dataIndex: 'ip',
      width: 140,
      render: (ip?: string) => ip || '—',
    },
    {
      title: '操作',
      width: 90,
      fixed: 'right',
      render: (_, record) => (
        <Button type="text" size="small" onClick={() => setActiveEvent(record)}>
          详情
        </Button>
      ),
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">安全审计</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="admin-filter-bar">
          <Space wrap>
            <UserSelect
              value={actorId}
              placeholder="按操作人筛选"
              style={{ width: 210 }}
              onChange={(uid) => {
                setLoading(true);
                setPage(1);
                setActorId(uid);
              }}
            />
            <Select
              allowClear
              placeholder="操作类型"
              value={action || undefined}
              options={AUDIT_ACTION_OPTIONS}
              style={{ width: 180 }}
              onChange={(val?: string) => {
                setLoading(true);
                setPage(1);
                setAction(val ?? '');
              }}
            />
            <Select
              value={severity}
              options={SEVERITY_OPTIONS}
              style={{ width: 120 }}
              onChange={(val: string) => {
                setLoading(true);
                setPage(1);
                setSeverity(val);
              }}
            />
            <Select
              value={outcome}
              options={OUTCOME_OPTIONS}
              style={{ width: 120 }}
              onChange={(val: string) => {
                setLoading(true);
                setPage(1);
                setOutcome(val);
              }}
            />
            <DatePicker.RangePicker
              showTime
              value={dateRange}
              placeholder={['开始时间', '结束时间']}
              style={{ width: 340 }}
              onChange={(val) => {
                setLoading(true);
                setPage(1);
                setDateRange(val);
              }}
            />
            <Button onClick={handleReset}>重置</Button>
          </Space>
        </div>

        <Table
          rowKey="event_id"
          loading={loading}
          columns={columns}
          data={items}
          scroll={{ x: 'max(100%, 1200px)' }}
          pagination={{
            current: page,
            pageSize: PAGE_SIZE,
            total: items.length < PAGE_SIZE ? (page - 1) * PAGE_SIZE + items.length : page * PAGE_SIZE + 1,
            simple: true,
            onChange: (next) => {
              setLoading(true);
              setPage(next);
            },
          }}
        />
      </Card>

      <Drawer
        title={activeEvent ? `审计详情 · ${formatAuditAction(activeEvent.action)}` : '审计详情'}
        visible={activeEvent !== null}
        width={620}
        footer={null}
        onCancel={() => setActiveEvent(null)}
      >
        {activeEvent && (
          <>
            <Descriptions
              column={2}
              border
              size="small"
              data={[
                { label: '发生时间', value: formatDateTime(activeEvent.ts) },
                { label: '操作人', value: renderActor(activeEvent) },
                {
                  label: '操作内容',
                  value: formatAuditSummary(activeEvent.action, activeEvent.metadata),
                  span: 2,
                },
                {
                  label: '安全级别',
                  value: (
                    <Tag
                      color={
                        (AUDIT_SEVERITY_META[activeEvent.severity] ?? { color: 'arcoblue' }).color
                      }
                    >
                      {(AUDIT_SEVERITY_META[activeEvent.severity] ?? { label: '常规' }).label}
                    </Tag>
                  ),
                },
                {
                  label: '执行结果',
                  value: (
                    <Tag
                      color={
                        (AUDIT_OUTCOME_META[activeEvent.outcome] ?? { color: 'green' }).color
                      }
                    >
                      {(AUDIT_OUTCOME_META[activeEvent.outcome] ?? { label: '成功' }).label}
                    </Tag>
                  ),
                },
                { label: '对象类型', value: formatResourceType(activeEvent.resource_type) },
                {
                  label: '关联用户',
                  value: activeEvent.target_user_id
                    ? resolveUser(activeEvent.target_user_id)
                    : '—',
                },
                { label: '来源 IP', value: activeEvent.ip || '—', span: 2 },
              ]}
            />

            <DiagnosticSection
              items={[
                { label: '事件编号', value: activeEvent.event_id },
                { label: '动作标识', value: activeEvent.action },
                { label: '操作人编号', value: activeEvent.actor_id },
                { label: '对象编号', value: activeEvent.resource_id },
                { label: '请求编号', value: activeEvent.request_id },
                { label: '追踪编号', value: activeEvent.trace_id },
                { label: '完整性校验摘要', value: activeEvent.event_hash },
                { label: '前置校验摘要', value: activeEvent.prev_hash },
                { label: '客户端标识', value: activeEvent.user_agent },
              ]}
              rawData={activeEvent.metadata}
              rawLabel="变更明细"
            />
          </>
        )}
      </Drawer>
    </div>
  );
}

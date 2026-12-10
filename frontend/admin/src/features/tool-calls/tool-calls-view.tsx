'use client';

import { useCallback, useEffect, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import {
  Button,
  Card,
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
import { useUserDirectory } from '@/hooks/use-user-directory';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import {
  formatDateTime,
  formatDurationMs,
  formatToolName,
  REVIEW_DECISION_META,
  TOOL_STATUS_META,
} from '@/lib/formatters/labels';
import type { ToolCallRecord } from '@/lib/types/admin';

const PAGE_SIZE = 30;

const DECISION_FILTER_OPTIONS = [
  { value: '', label: '全部审核结果' },
  { value: 'deny', label: '审核拒绝' },
  { value: 'allow', label: '审核通过' },
  { value: 'skipped', label: '免审放行' },
];

export function ToolCallsView() {
  const searchParams = useSearchParams();
  const initialDecision = searchParams.get('review_decision') ?? '';
  const { resolveUser } = useUserDirectory();
  const [items, setItems] = useState<ToolCallRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [decisionFilter, setDecisionFilter] = useState(initialDecision);
  const [page, setPage] = useState(1);
  const [reloadTick, setReloadTick] = useState(0);
  const [activeRecord, setActiveRecord] = useState<ToolCallRecord | null>(null);

  useEffect(() => {
    let active = true;
    adminApi
      .listToolCalls({
        review_decision: decisionFilter || undefined,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (active) setItems(res.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载工具审核记录失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [decisionFilter, page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const columns: TableColumnProps<ToolCallRecord>[] = [
    {
      title: '所属用户',
      width: 180,
      render: (_, record) => resolveUser(record.user_id),
    },
    {
      title: '工具名称',
      dataIndex: 'tool_name',
      width: 180,
      render: (name: string) => formatToolName(name),
    },
    {
      title: '步骤',
      dataIndex: 'step_no',
      width: 80,
      render: (n: number) => `第 ${n} 步`,
    },
    {
      title: '执行状态',
      dataIndex: 'status',
      width: 100,
      render: (val: string) => {
        const meta = TOOL_STATUS_META[val] ?? { label: '未知', color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '审核结论',
      dataIndex: 'review_decision',
      width: 110,
      render: (val: string) => {
        const meta = REVIEW_DECISION_META[val] ?? { label: '免审放行', color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '审核说明',
      dataIndex: 'review_reason',
      width: 240,
      render: (val: string) => (
        <span className="line-clamp-2">{val || '—'}</span>
      ),
    },
    {
      title: '耗时',
      dataIndex: 'duration_ms',
      width: 100,
      render: (ms: number) => formatDurationMs(ms),
    },
    {
      title: '调用时间',
      dataIndex: 'started_at',
      width: 180,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '操作',
      width: 90,
      fixed: 'right',
      render: (_, record) => (
        <Button type="text" size="small" onClick={() => setActiveRecord(record)}>
          详情
        </Button>
      ),
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">工具审核</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="admin-filter-bar">
          <Space>
            <Select
              value={decisionFilter}
              options={DECISION_FILTER_OPTIONS}
              style={{ width: 180 }}
              onChange={(val: string) => {
                setLoading(true);
                setPage(1);
                setDecisionFilter(val);
              }}
            />
          </Space>
        </div>

        <Table
          rowKey="id"
          loading={loading}
          columns={columns}
          data={items}
          scroll={{ x: 'max(100%, 1240px)' }}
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
        title={activeRecord ? `工具调用详情 · ${formatToolName(activeRecord.tool_name)}` : '详情'}
        visible={activeRecord !== null}
        width={640}
        footer={null}
        onCancel={() => setActiveRecord(null)}
      >
        {activeRecord && (
          <>
            <Descriptions
              column={2}
              border
              size="small"
              data={[
                { label: '所属用户', value: resolveUser(activeRecord.user_id) },
                { label: '工具名称', value: formatToolName(activeRecord.tool_name) },
                {
                  label: '执行状态',
                  value: (
                    <Tag color={(TOOL_STATUS_META[activeRecord.status] ?? { color: 'gray' }).color}>
                      {(TOOL_STATUS_META[activeRecord.status] ?? { label: '未知' }).label}
                    </Tag>
                  ),
                },
                {
                  label: '审核结论',
                  value: (
                    <Tag
                      color={
                        (REVIEW_DECISION_META[activeRecord.review_decision] ?? { color: 'gray' })
                          .color
                      }
                    >
                      {(REVIEW_DECISION_META[activeRecord.review_decision] ?? { label: '免审放行' }).label}
                    </Tag>
                  ),
                },
                { label: '执行耗时', value: formatDurationMs(activeRecord.duration_ms) },
                { label: '执行步骤', value: `第 ${activeRecord.step_no} 步` },
                { label: '开始时间', value: formatDateTime(activeRecord.started_at) },
                { label: '结束时间', value: formatDateTime(activeRecord.finished_at) },
                { label: '审核说明', value: activeRecord.review_reason || '—', span: 2 },
              ]}
            />

            {activeRecord.output_content ? (
              <div className="mt-4">
                <div className="mb-1.5 text-sm font-medium text-[var(--color-text-1)]">返回结果</div>
                <pre className="admin-mono-pre">{activeRecord.output_content}</pre>
              </div>
            ) : null}

            <DiagnosticSection
              items={[
                { label: '原始工具名', value: activeRecord.tool_name },
                { label: '调用记录编号', value: activeRecord.id },
                { label: '运行编号', value: activeRecord.run_id },
                { label: '助手编号', value: activeRecord.assistant_id },
                { label: '上游调用编号', value: activeRecord.provider_call_id },
              ]}
              rawData={activeRecord.arguments}
              rawLabel="调用参数"
            />
          </>
        )}
      </Drawer>
    </div>
  );
}

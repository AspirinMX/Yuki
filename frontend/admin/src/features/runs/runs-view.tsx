'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import {
  Alert,
  Button,
  Card,
  Descriptions,
  Drawer,
  Empty,
  InputNumber,
  Message,
  Select,
  Space,
  Spin,
  Table,
  Tabs,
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
  formatNumber,
  formatPercent,
  formatToolName,
  REMINDER_TRIGGER_LABEL,
  REVIEW_DECISION_META,
  RUN_STATUS_META,
  RUN_TRIGGER_META,
  TOOL_STATUS_META,
} from '@/lib/formatters/labels';
import type { AgentRun, RunTrace, ToolCallRecord } from '@/lib/types/admin';

const PAGE_SIZE = 30;

const STATUS_FILTER_OPTIONS = [
  { value: '', label: '全部状态' },
  { value: 'running', label: '运行中' },
  { value: 'completed', label: '已完成' },
  { value: 'force_stopped', label: '超步强停' },
  { value: 'insufficient_credits', label: '额度不足' },
  { value: 'failed', label: '执行失败' },
  { value: 'cancelled', label: '已取消' },
];

export function RunsView() {
  const searchParams = useSearchParams();
  const initialStatus = searchParams.get('status') ?? '';
  const { resolveUser } = useUserDirectory();
  const [items, setItems] = useState<AgentRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [statusFilter, setStatusFilter] = useState(initialStatus);
  const [minStepsDraft, setMinStepsDraft] = useState<number | undefined>(undefined);
  const [minSteps, setMinSteps] = useState<number | undefined>(undefined);
  const minStepsTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const traceSeqRef = useRef(0);
  const [page, setPage] = useState(1);
  const [reloadTick, setReloadTick] = useState(0);

  const [traceVisible, setTraceVisible] = useState(false);
  const [traceLoading, setTraceLoading] = useState(false);
  const [traceData, setTraceData] = useState<RunTrace | null>(null);

  useEffect(() => {
    return () => {
      if (minStepsTimerRef.current) clearTimeout(minStepsTimerRef.current);
    };
  }, []);

  useEffect(() => {
    let active = true;
    adminApi
      .listRuns({
        status: statusFilter || undefined,
        min_steps: minSteps && minSteps > 0 ? minSteps : undefined,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (active) setItems(res.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载运行记录失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [statusFilter, minSteps, page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const openTrace = async (run: AgentRun) => {
    const seq = ++traceSeqRef.current;
    setTraceVisible(true);
    setTraceLoading(true);
    setTraceData(null);
    try {
      const res = await adminApi.getRunTrace(run.id);
      if (seq === traceSeqRef.current) {
        setTraceData(res);
      }
    } catch (err) {
      if (seq === traceSeqRef.current) {
        Message.error(err instanceof ApiError ? err.message : '加载运行追踪失败');
      }
    } finally {
      if (seq === traceSeqRef.current) {
        setTraceLoading(false);
      }
    }
  };

  const columns: TableColumnProps<AgentRun>[] = [
    {
      title: '所属用户',
      width: 190,
      render: (_, record) => resolveUser(record.user_id),
    },
    {
      title: '触发方式',
      dataIndex: 'trigger_type',
      width: 110,
      render: (val: string) => {
        const meta = RUN_TRIGGER_META[val] ?? { label: '用户消息', color: 'arcoblue' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '运行状态',
      dataIndex: 'status',
      width: 120,
      render: (val: string) => {
        const meta = RUN_STATUS_META[val] ?? { label: '处理中', color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '总步数',
      dataIndex: 'total_steps',
      width: 140,
      render: (steps: number, record) => (
        <Space size={6}>
          <span>{steps} 步</span>
          {record.soft_warned_at ? <Tag color="orange" size="small">曾达提醒</Tag> : null}
        </Space>
      ),
    },
    {
      title: '末轮输入 / 缓存命中',
      width: 190,
      render: (_, record) => {
        const ratio =
          record.last_input_tokens > 0
            ? record.last_cached_tokens / record.last_input_tokens
            : 0;
        return (
          <span>
            {formatNumber(record.last_input_tokens)}
            <span className="ml-2 text-xs text-[var(--color-text-3)]">
              ({formatPercent(ratio)})
            </span>
          </span>
        );
      },
    },
    {
      title: '开始时间',
      dataIndex: 'started_at',
      width: 180,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '结束时间',
      dataIndex: 'finished_at',
      width: 180,
      render: (val?: string | null) => formatDateTime(val),
    },
    {
      title: '操作',
      width: 110,
      fixed: 'right',
      render: (_, record) => (
        <Button type="text" size="small" onClick={() => void openTrace(record)}>
          查看追踪
        </Button>
      ),
    },
  ];

  const traceToolColumns: TableColumnProps<ToolCallRecord>[] = [
    {
      title: '步骤',
      dataIndex: 'step_no',
      width: 72,
      render: (n: number) => `第 ${n} 步`,
    },
    {
      title: '工具',
      dataIndex: 'tool_name',
      width: 170,
      render: (name: string) => formatToolName(name),
    },
    {
      title: '执行状态',
      dataIndex: 'status',
      width: 96,
      render: (val: string) => {
        const meta = TOOL_STATUS_META[val] ?? { label: '未知', color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '审核结论',
      dataIndex: 'review_decision',
      width: 100,
      render: (val: string) => {
        const meta = REVIEW_DECISION_META[val] ?? { label: '免审放行', color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '耗时',
      dataIndex: 'duration_ms',
      width: 96,
      render: (ms: number) => formatDurationMs(ms),
    },
    {
      title: '审核说明',
      dataIndex: 'review_reason',
      render: (val: string) => val || '—',
    },
  ];

  const run = traceData?.run;
  const runStatusMeta = run ? (RUN_STATUS_META[run.status] ?? { label: '处理中', color: 'gray' }) : null;

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">运行记录</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="admin-filter-bar">
          <Space wrap>
            <Select
              value={statusFilter}
              options={STATUS_FILTER_OPTIONS}
              style={{ width: 160 }}
              onChange={(val: string) => {
                setLoading(true);
                setPage(1);
                setStatusFilter(val);
              }}
            />
            <InputNumber
              min={0}
              placeholder="最小步数"
              suffix="步"
              value={minStepsDraft}
              style={{ width: 160 }}
              onChange={(val) => {
                const next = typeof val === 'number' ? val : undefined;
                setMinStepsDraft(next);
                if (minStepsTimerRef.current) clearTimeout(minStepsTimerRef.current);
                minStepsTimerRef.current = setTimeout(() => {
                  setLoading(true);
                  setPage(1);
                  setMinSteps(next);
                }, 350);
              }}
            />
          </Space>
        </div>

        <Table
          rowKey="id"
          loading={loading}
          columns={columns}
          data={items}
          scroll={{ x: 'max(100%, 1180px)' }}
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
        title={
          run && runStatusMeta
            ? `运行追踪 · ${runStatusMeta.label}（${run.total_steps} 步）`
            : '运行追踪'
        }
        visible={traceVisible}
        width={780}
        footer={null}
        onCancel={() => setTraceVisible(false)}
      >
        {traceLoading ? (
          <div className="flex justify-center py-16">
            <Spin size={28} />
          </div>
        ) : traceData && run ? (
          <>
            <Descriptions
              column={2}
              border
              size="small"
              data={[
                { label: '所属用户', value: resolveUser(run.user_id) },
                {
                  label: '触发方式',
                  value: (
                    <Tag color={(RUN_TRIGGER_META[run.trigger_type] ?? { color: 'arcoblue' }).color}>
                      {(RUN_TRIGGER_META[run.trigger_type] ?? { label: '用户消息' }).label}
                    </Tag>
                  ),
                },
                {
                  label: '运行状态',
                  value: runStatusMeta ? (
                    <Tag color={runStatusMeta.color}>{runStatusMeta.label}</Tag>
                  ) : (
                    '—'
                  ),
                },
                {
                  label: '总步数',
                  value: run.soft_warned_at
                    ? `${run.total_steps} 步（第 ${run.soft_warned_at} 步触发提醒）`
                    : `${run.total_steps} 步`,
                },
                {
                  label: '末轮输入 / 缓存',
                  value: `${formatNumber(run.last_input_tokens)} / ${formatNumber(run.last_cached_tokens)} tokens`,
                },
                {
                  label: '末轮输出',
                  value: `${formatNumber(run.last_output_tokens)} tokens`,
                },
                { label: '开始时间', value: formatDateTime(run.started_at) },
                { label: '结束时间', value: formatDateTime(run.finished_at) },
              ]}
            />

            <Tabs defaultActiveTab="tools" style={{ marginTop: 16 }}>
              <Tabs.TabPane
                key="tools"
                title={`工具调用（${traceData.tool_calls?.length ?? 0}）`}
              >
                <Table
                  rowKey="id"
                  size="small"
                  pagination={false}
                  columns={traceToolColumns}
                  data={traceData.tool_calls ?? []}
                  expandedRowRender={(record) => (
                    <div className="space-y-3 py-1">
                      {record.output_content ? (
                        <div>
                          <div className="mb-1 text-xs text-[var(--color-text-3)]">返回结果</div>
                          <pre className="admin-mono-pre">{record.output_content}</pre>
                        </div>
                      ) : null}
                          {run.status === 'failed' || run.status === 'insufficient_credits' ? (
                  <Alert
                    type="error"
                    className="mb-4"
                    content={
                      run.status === 'insufficient_credits'
                        ? '该次运行因用户可用额度不足而中止。'
                        : '该次运行执行失败，可展开底部「技术诊断信息」查看详细异常。'
                    }
                  />
                ) : null}

            <DiagnosticSection
                        title="工具调用技术详情"
                        items={[
                          { label: '原始工具名', value: record.tool_name },
                          { label: '调用记录编号', value: record.id },
                          { label: '上游调用编号', value: record.provider_call_id },
                        ]}
                        rawData={record.arguments}
                        rawLabel="调用参数"
                      />
                    </div>
                  )}
                />
              </Tabs.TabPane>

              <Tabs.TabPane
                key="reminders"
                title={`系统上下文提醒（${traceData.system_reminders?.length ?? 0}）`}
              >
                {(traceData.system_reminders ?? []).length === 0 ? (
                  <Empty description="本次运行无系统提醒记录" />
                ) : (
                  <div className="space-y-3">
                    {traceData.system_reminders.map((rem) => (
                      <Card key={rem.id} size="small" bordered>
                        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                          <Space size={6}>
                            <Tag color="arcoblue">第 {rem.step_no} 步</Tag>
                            {(rem.trigger_kinds ?? []).map((kind) => (
                              <Tag key={kind} size="small">
                                {REMINDER_TRIGGER_LABEL[kind] ?? '系统事件'}
                              </Tag>
                            ))}
                          </Space>
                          <span className="text-xs text-[var(--color-text-3)]">
                            {formatDateTime(rem.created_at)}
                          </span>
                        </div>
                        <pre className="admin-mono-pre">{rem.rendered_content}</pre>
                      </Card>
                    ))}
                  </div>
                )}
              </Tabs.TabPane>
            </Tabs>

                {run.status === 'failed' || run.status === 'insufficient_credits' ? (
                  <Alert
                    type="error"
                    className="mb-4"
                    content={
                      run.status === 'insufficient_credits'
                        ? '该次运行因用户可用额度不足而中止。'
                        : '该次运行执行失败，可展开底部「技术诊断信息」查看详细异常。'
                    }
                  />
                ) : null}

            <DiagnosticSection
              items={[
                { label: '运行编号', value: run.id },
                { label: '用户编号', value: run.user_id },
                { label: '助手编号', value: run.assistant_id },
                { label: '调度流水号', value: run.workflow_id },
              ]}
              rawData={run.error_info}
              rawLabel="错误详情"
            />
          </>
        ) : (
          <Empty description="暂无追踪数据" />
        )}
      </Drawer>
    </div>
  );
}

'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Drawer,
  Empty,
  Form,
  Grid,
  Input,
  InputNumber,
  InputTag,
  Message,
  Modal,
  Result,
  Select,
  Space,
  Spin,
  Switch,
  Tabs,
  Tag,
  Tooltip,
} from '@arco-design/web-react';
import {
  IconDelete,
  IconHistory,
  IconPlus,
  IconQuestionCircle,
  IconRefresh,
  IconSave,
} from '@arco-design/web-react/icon';
import { DiagnosticSection } from '@/components/common/diagnostic-section';
import { UserSelect } from '@/components/common/user-select';
import { useUserDirectory } from '@/hooks/use-user-directory';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatDateTime, TOOL_SELECT_OPTIONS } from '@/lib/formatters/labels';
import type { RiskPolicy, RiskPolicySpec, UserRiskOverride } from '@/lib/types/admin';

const { Row, Col } = Grid;

const TOOL_PATTERN_OPTIONS = [
  { value: 'sandbox_*', label: '全部沙箱工具' },
  { value: 'sandbox_shell_*', label: '全部沙箱终端工具' },
  { value: 'sandbox_file_*', label: '全部沙箱文件工具' },
  { value: 'mcp_*', label: '全部外部扩展工具' },
  ...TOOL_SELECT_OPTIONS,
];

const EMPTY_SPEC: RiskPolicySpec = {
  tool_avc: {
    denied_tools: [],
    review_required_tools: [],
    max_calls_per_run: 0,
    blocked_arg_patterns: [],
  },
  sandbox_egress: {
    blocked_domains: [],
    blocked_ips: [],
    blocked_ports: [],
    block_bittorrent: true,
    allowed_rustfs_hosts: [],
  },
  llm_audit: {
    capture_raw_request: true,
    strip_base64: true,
  },
  user_overrides: {},
};

function normalizeSpec(spec?: RiskPolicySpec | null): RiskPolicySpec {
  if (!spec) return structuredClone(EMPTY_SPEC);
  return {
    tool_avc: {
      denied_tools: [...(spec.tool_avc?.denied_tools ?? [])],
      review_required_tools: [...(spec.tool_avc?.review_required_tools ?? [])],
      max_calls_per_run: spec.tool_avc?.max_calls_per_run ?? 0,
      blocked_arg_patterns: [...(spec.tool_avc?.blocked_arg_patterns ?? [])],
    },
    sandbox_egress: {
      blocked_domains: [...(spec.sandbox_egress?.blocked_domains ?? [])],
      blocked_ips: [...(spec.sandbox_egress?.blocked_ips ?? [])],
      blocked_ports: [...(spec.sandbox_egress?.blocked_ports ?? [])],
      block_bittorrent: spec.sandbox_egress?.block_bittorrent ?? true,
      allowed_rustfs_hosts: [...(spec.sandbox_egress?.allowed_rustfs_hosts ?? [])],
    },
    llm_audit: {
      capture_raw_request: spec.llm_audit?.capture_raw_request ?? true,
      strip_base64: spec.llm_audit?.strip_base64 ?? true,
    },
    user_overrides: structuredClone(spec.user_overrides ?? {}),
  };
}

function validateRegex(pattern: string): string | null {
  if (!pattern.trim()) return '规则不能为空';
  try {
    new RegExp(pattern);
    return null;
  } catch {
    return '正则表达式语法无效';
  }
}

export function RiskPoliciesView() {
  const { resolveUser } = useUserDirectory();
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);
  const [activePolicy, setActivePolicy] = useState<RiskPolicy | null>(null);
  const [versions, setVersions] = useState<RiskPolicy[]>([]);
  const [draft, setDraft] = useState<RiskPolicySpec>(structuredClone(EMPTY_SPEC));

  const [selectedUserId, setSelectedUserId] = useState<string | undefined>(undefined);
  const [historyVisible, setHistoryVisible] = useState(false);

  const [publishVisible, setPublishVisible] = useState(false);
  const [publishNote, setPublishNote] = useState('');
  const [publishing, setPublishing] = useState(false);

  useEffect(() => {
    let active = true;
    adminApi
      .listRiskPolicies({ limit: 30 })
      .then((res) => {
        if (!active) return;
        const current = res.active ?? res.versions?.[0] ?? null;
        setActivePolicy(current);
        setVersions(res.versions ?? []);
        setDraft(normalizeSpec(current?.spec));
        setLoadError(false);
      })
      .catch((err) => {
        if (active) {
          setLoadError(true);
          Message.error(err instanceof ApiError ? err.message : '加载风控策略失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setLoadError(false);
    setReloadTick((n) => n + 1);
  }, []);

  const isDirty = useMemo(() => {
    const baseline = normalizeSpec(activePolicy?.spec);
    return JSON.stringify(draft) !== JSON.stringify(baseline);
  }, [activePolicy, draft]);

  const canPublish = !loadError && (!activePolicy || isDirty);

  useEffect(() => {
    if (!isDirty) return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [isDirty]);

  const regexErrors = useMemo(
    () => draft.tool_avc.blocked_arg_patterns.map((p) => validateRegex(p)),
    [draft.tool_avc.blocked_arg_patterns],
  );
  const hasInvalidRegex = regexErrors.some((err) => err !== null);

  const updateToolAVC = (patch: Partial<RiskPolicySpec['tool_avc']>) => {
    setDraft((prev) => ({ ...prev, tool_avc: { ...prev.tool_avc, ...patch } }));
  };

  const updateEgress = (patch: Partial<RiskPolicySpec['sandbox_egress']>) => {
    setDraft((prev) => ({ ...prev, sandbox_egress: { ...prev.sandbox_egress, ...patch } }));
  };

  const updateAudit = (patch: Partial<RiskPolicySpec['llm_audit']>) => {
    setDraft((prev) => ({ ...prev, llm_audit: { ...prev.llm_audit, ...patch } }));
  };

  const addUserOverride = () => {
    if (!selectedUserId) {
      Message.warning('请先选择要配置限制的用户');
      return;
    }
    setDraft((prev) => ({
      ...prev,
      user_overrides: {
        ...(prev.user_overrides ?? {}),
        [selectedUserId]: {
          disable_sandbox: false,
          denied_tools: [],
          review_required_tools: [],
          max_calls_per_run: null,
        },
      },
    }));
    setSelectedUserId(undefined);
  };

  const updateUserOverride = (uid: string, patch: Partial<UserRiskOverride>) => {
    setDraft((prev) => {
      const current = prev.user_overrides?.[uid] ?? {};
      return {
        ...prev,
        user_overrides: {
          ...(prev.user_overrides ?? {}),
          [uid]: { ...current, ...patch },
        },
      };
    });
  };

  const removeUserOverride = (uid: string) => {
    setDraft((prev) => {
      const next = { ...(prev.user_overrides ?? {}) };
      delete next[uid];
      return { ...prev, user_overrides: next };
    });
  };

  const openPublishConfirm = () => {
    if (hasInvalidRegex) {
      Message.error('请先修正无效的高危参数拦截规则');
      return;
    }
    setPublishNote('');
    setPublishVisible(true);
  };

  const handlePublish = async () => {
    const cleanNote = publishNote.trim();
    if (!cleanNote) {
      Message.warning('请填写简短的变更备注');
      return;
    }
    setPublishing(true);
    try {
      const cleanSpec: RiskPolicySpec = {
        ...draft,
        tool_avc: {
          ...draft.tool_avc,
          blocked_arg_patterns: draft.tool_avc.blocked_arg_patterns
            .map((p) => p.trim())
            .filter(Boolean),
        },
      };
      await adminApi.dispatchRiskPolicy({
        note: cleanNote,
        spec: cleanSpec,
      });
      Message.success('新风控策略已发布并实时生效');
      setPublishVisible(false);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '发布风控策略失败');
    } finally {
      setPublishing(false);
    }
  };

  const overrideEntries = Object.entries(draft.user_overrides ?? {});

  return (
    <div>
      <div className="admin-page-header">
        <Space size={10}>
          <h1 className="admin-page-title">风控策略</h1>
          {activePolicy ? <Tag color="green">生效中</Tag> : !loading && !loadError ? <Tag color="gray">未发布</Tag> : null}
          {isDirty ? <Tag color="orange">有未发布更改</Tag> : null}
        </Space>

        <Space>
          <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
            刷新
          </Button>
          <Button icon={<IconHistory />} onClick={() => setHistoryVisible(true)}>
            历史版本
          </Button>
          <Button
            disabled={!isDirty}
            onClick={() => setDraft(normalizeSpec(activePolicy?.spec))}
          >
            放弃更改
          </Button>
          <Button
            type="primary"
            icon={<IconSave />}
            disabled={!canPublish || hasInvalidRegex}
            onClick={openPublishConfirm}
          >
            发布策略
          </Button>
        </Space>
      </div>

      <Card>
        {loading ? (
          <div className="flex justify-center py-16">
            <Spin size={28} />
          </div>
        ) : loadError ? (
          <Result
            status="error"
            title="风控策略加载失败"
            extra={
              <Button type="primary" onClick={triggerReload}>
                重新加载
              </Button>
            }
          />
        ) : (
          <Tabs defaultActiveTab="tools">
            <Tabs.TabPane key="tools" title="工具调用管控">
              <Form layout="vertical" style={{ maxWidth: 760, marginTop: 8 }}>
                <Form.Item label="全局禁用工具">
                  <Select
                    mode="multiple"
                    allowCreate
                    allowClear
                    placeholder="选择或输入需禁用的工具"
                    options={TOOL_PATTERN_OPTIONS}
                    value={draft.tool_avc.denied_tools}
                    onChange={(val: string[]) => updateToolAVC({ denied_tools: val })}
                  />
                </Form.Item>

                <Form.Item label="强制审核工具">
                  <Select
                    mode="multiple"
                    allowCreate
                    allowClear
                    placeholder="选择或输入每次调用都必须经过审核的工具"
                    options={TOOL_PATTERN_OPTIONS}
                    value={draft.tool_avc.review_required_tools}
                    onChange={(val: string[]) => updateToolAVC({ review_required_tools: val })}
                  />
                </Form.Item>

                <Form.Item label="单轮调用上限">
                  <InputNumber
                    min={0}
                    placeholder="不限"
                    suffix="次"
                    style={{ width: 240 }}
                    value={draft.tool_avc.max_calls_per_run > 0 ? draft.tool_avc.max_calls_per_run : undefined}
                    onChange={(val) =>
                      updateToolAVC({ max_calls_per_run: typeof val === 'number' && val > 0 ? val : 0 })
                    }
                  />
                </Form.Item>

                <Form.Item
                  label={
                    <Space size={4}>
                      <span>高危参数拦截规则</span>
                      <Tooltip content="支持正则表达式，工具入参命中任意规则即直接拦截">
                        <IconQuestionCircle style={{ color: 'var(--color-text-3)' }} />
                      </Tooltip>
                    </Space>
                  }
                >
                  <div className="space-y-2">
                    {draft.tool_avc.blocked_arg_patterns.map((pattern, index) => {
                      const errMsg = regexErrors[index];
                      return (
                        <div key={index} className="space-y-1">
                          <div className="flex items-center gap-2">
                            <Input
                              value={pattern}
                              error={Boolean(errMsg)}
                              placeholder="如 rm\\s+-rf\\s+/"
                              onChange={(val) => {
                                const next = [...draft.tool_avc.blocked_arg_patterns];
                                next[index] = val;
                                updateToolAVC({ blocked_arg_patterns: next });
                              }}
                            />
                            <Button
                              type="text"
                              status="danger"
                              icon={<IconDelete />}
                              onClick={() => {
                                const next = draft.tool_avc.blocked_arg_patterns.filter(
                                  (_, idx) => idx !== index,
                                );
                                updateToolAVC({ blocked_arg_patterns: next });
                              }}
                            />
                          </div>
                          {errMsg ? (
                            <div className="text-xs text-[rgb(var(--red-6))]">{errMsg}</div>
                          ) : null}
                        </div>
                      );
                    })}
                    <Button
                      type="dashed"
                      size="small"
                      icon={<IconPlus />}
                      onClick={() =>
                        updateToolAVC({
                          blocked_arg_patterns: [...draft.tool_avc.blocked_arg_patterns, ''],
                        })
                      }
                    >
                      添加拦截规则
                    </Button>
                  </div>
                </Form.Item>
              </Form>
            </Tabs.TabPane>

            <Tabs.TabPane key="egress" title="沙箱网络限制">
              <Form layout="vertical" style={{ maxWidth: 760, marginTop: 8 }}>
                <Form.Item label="拦截域名">
                  <InputTag
                    allowClear
                    placeholder="输入域名后回车添加"
                    value={draft.sandbox_egress.blocked_domains}
                    onChange={(val) => updateEgress({ blocked_domains: val })}
                  />
                </Form.Item>

                <Form.Item label="拦截 IP 与网段">
                  <InputTag
                    allowClear
                    placeholder="如 169.254.169.254/32，回车添加"
                    value={draft.sandbox_egress.blocked_ips}
                    onChange={(val) => updateEgress({ blocked_ips: val })}
                  />
                </Form.Item>

                <Form.Item label="拦截端口">
                  <InputTag
                    allowClear
                    placeholder="如 25 或 6881-6889，回车添加"
                    value={draft.sandbox_egress.blocked_ports}
                    onChange={(val) => updateEgress({ blocked_ports: val })}
                  />
                </Form.Item>

                <Form.Item label="屏蔽 BT 下载流量">
                  <Switch
                    checked={draft.sandbox_egress.block_bittorrent}
                    onChange={(checked) => updateEgress({ block_bittorrent: checked })}
                  />
                </Form.Item>

                <Form.Item label="内部文件存储放行地址">
                  <InputTag
                    allowClear
                    placeholder="输入允许沙箱中转文件的内网地址后回车"
                    value={draft.sandbox_egress.allowed_rustfs_hosts}
                    onChange={(val) => updateEgress({ allowed_rustfs_hosts: val })}
                  />
                </Form.Item>
              </Form>
            </Tabs.TabPane>

            <Tabs.TabPane key="audit" title="模型调用留痕">
              <Form layout="vertical" style={{ maxWidth: 560, marginTop: 8 }}>
                <Form.Item label="记录模型调用脱敏快照">
                  <Switch
                    checked={draft.llm_audit.capture_raw_request}
                    onChange={(checked) => updateAudit({ capture_raw_request: checked })}
                  />
                </Form.Item>

                <Form.Item label="图片与文件内容自动脱敏">
                  <Switch
                    checked={draft.llm_audit.strip_base64}
                    onChange={(checked) => updateAudit({ strip_base64: checked })}
                  />
                </Form.Item>
              </Form>
            </Tabs.TabPane>

            <Tabs.TabPane key="overrides" title={`单用户专项限制（${overrideEntries.length}）`}>
              <div className="mt-2 space-y-4">
                <Space>
                  <UserSelect
                    value={selectedUserId}
                    excludeIds={overrideEntries.map(([uid]) => uid)}
                    onChange={(uid) => setSelectedUserId(uid)}
                    style={{ width: 320 }}
                  />
                  <Button type="primary" icon={<IconPlus />} onClick={addUserOverride}>
                    添加专项限制
                  </Button>
                </Space>

                {overrideEntries.length === 0 ? (
                  <Empty description="暂无单用户专项限制" />
                ) : (
                  <div className="space-y-3">
                    {overrideEntries.map(([uid, ov]) => (
                      <Card
                        key={uid}
                        size="small"
                        bordered
                        title={resolveUser(uid)}
                        extra={
                          <Button
                            type="text"
                            size="small"
                            status="danger"
                            icon={<IconDelete />}
                            onClick={() => removeUserOverride(uid)}
                          >
                            移除
                          </Button>
                        }
                      >
                        <Form layout="vertical">
                          <Row gutter={16}>
                            <Col xs={24} md={8}>
                              <Form.Item label="禁用云端沙箱">
                                <Switch
                                  checked={Boolean(ov.disable_sandbox)}
                                  onChange={(checked) =>
                                    updateUserOverride(uid, { disable_sandbox: checked })
                                  }
                                />
                              </Form.Item>
                            </Col>
                            <Col xs={24} md={8}>
                              <Form.Item label="单轮调用上限">
                                <InputNumber
                                  min={0}
                                  placeholder="继承全局"
                                  suffix="次"
                                  style={{ width: '100%' }}
                                  value={ov.max_calls_per_run ?? undefined}
                                  onChange={(val) =>
                                    updateUserOverride(uid, {
                                      max_calls_per_run: typeof val === 'number' ? val : null,
                                    })
                                  }
                                />
                              </Form.Item>
                            </Col>
                          </Row>

                          <Row gutter={16}>
                            <Col xs={24} md={12}>
                              <Form.Item label="禁用工具">
                                <Select
                                  mode="multiple"
                                  allowCreate
                                  allowClear
                                  placeholder="选择该用户禁用的工具"
                                  options={TOOL_PATTERN_OPTIONS}
                                  value={ov.denied_tools ?? []}
                                  onChange={(val: string[]) =>
                                    updateUserOverride(uid, { denied_tools: val })
                                  }
                                />
                              </Form.Item>
                            </Col>
                            <Col xs={24} md={12}>
                              <Form.Item label="强制审核工具">
                                <Select
                                  mode="multiple"
                                  allowCreate
                                  allowClear
                                  placeholder="选择该用户需强制审核的工具"
                                  options={TOOL_PATTERN_OPTIONS}
                                  value={ov.review_required_tools ?? []}
                                  onChange={(val: string[]) =>
                                    updateUserOverride(uid, { review_required_tools: val })
                                  }
                                />
                              </Form.Item>
                            </Col>
                          </Row>
                        </Form>
                      </Card>
                    ))}
                  </div>
                )}
              </div>
            </Tabs.TabPane>
          </Tabs>
        )}
      </Card>

      <Modal
        title="确认发布新风控策略"
        visible={publishVisible}
        confirmLoading={publishing}
        okText="确认发布"
        cancelText="取消"
        okButtonProps={{ status: 'danger' }}
        onOk={() => void handlePublish()}
        onCancel={() => setPublishVisible(false)}
      >
        <p className="mb-4 mt-0 text-sm text-[var(--color-text-2)]">
          发布后将立即应用于全站助手的工具调用与沙箱网络访问。
        </p>
        <Form layout="vertical">
          <Form.Item label="变更备注" required>
            <Input
              value={publishNote}
              placeholder="如 临时限制高危端口或调整审核工具"
              onChange={(val) => setPublishNote(val)}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title="历史版本"
        visible={historyVisible}
        width={560}
        footer={null}
        onCancel={() => setHistoryVisible(false)}
      >
        {versions.length === 0 ? (
          <Empty description="暂无历史策略" />
        ) : (
          <div className="space-y-3">
            {versions.map((pol) => (
              <Card
                key={pol.version}
                size="small"
                bordered
                title={
                  <Space size={8}>
                    <span>快照 #{pol.version}</span>
                    {pol.active ? <Tag color="green">当前生效</Tag> : null}
                  </Space>
                }
                extra={
                  <Button
                    type="text"
                    size="small"
                    onClick={() => {
                      const applySnapshot = () => {
                        setDraft(normalizeSpec(pol.spec));
                        setHistoryVisible(false);
                        Message.info(`已载入快照 #${pol.version} 为编辑草稿`);
                      };
                      if (isDirty) {
                        Modal.confirm({
                          title: '覆盖当前未发布的草稿？',
                          content: '载入历史快照将覆盖你当前的未发布修改。',
                          okText: '确认覆盖',
                          cancelText: '取消',
                          okButtonProps: { status: 'danger' },
                          onOk: applySnapshot,
                        });
                      } else {
                        applySnapshot();
                      }
                    }}
                  >
                    载入为草稿
                  </Button>
                }
              >
                <div className="space-y-1 text-sm">
                  <div>{pol.note || '无变更备注'}</div>
                  <div className="flex flex-wrap gap-4 text-xs text-[var(--color-text-3)]">
                    <span>发布人：{pol.created_by ? resolveUser(pol.created_by, '系统预设') : '系统预设'}</span>
                    <span>时间：{formatDateTime(pol.created_at)}</span>
                  </div>
                </div>
                <DiagnosticSection
                  title="策略快照诊断信息"
                  items={[{ label: '策略版本号', value: pol.version }]}
                  rawData={pol.spec}
                  rawLabel="策略配置详情"
                />
              </Card>
            ))}
          </div>
        )}
      </Drawer>
    </div>
  );
}

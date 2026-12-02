'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  DatePicker,
  Descriptions,
  Drawer,
  Form,
  Input,
  InputNumber,
  Message,
  Modal,
  Space,
  Switch,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconCopy, IconDelete, IconEdit, IconPlus, IconRefresh } from '@arco-design/web-react/icon';
import { DiagnosticSection } from '@/components/common/diagnostic-section';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatDateTime, getInviteStatusMeta } from '@/lib/formatters/labels';
import type { InviteCode, InviteRedemption } from '@/lib/types/admin';

interface CreateInviteForm {
  count: number;
  code?: string;
  prefix?: string;
  max_uses?: number;
  expires_at?: string;
  note?: string;
}

interface EditInviteForm {
  note?: string;
  max_uses?: number;
  expires_at?: string;
  disabled: boolean;
}

const PAGE_SIZE = 50;

export function InvitesView() {
  const [items, setItems] = useState<InviteCode[]>([]);
  const [loading, setLoading] = useState(true);
  const [page, setPage] = useState(1);
  const [reloadTick, setReloadTick] = useState(0);

  const [createVisible, setCreateVisible] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createForm] = Form.useForm<CreateInviteForm>();
  const [createCount, setCreateCount] = useState(1);
  const [generatedCodes, setGeneratedCodes] = useState<InviteCode[]>([]);

  const [editing, setEditing] = useState<InviteCode | null>(null);
  const [savingEdit, setSavingEdit] = useState(false);
  const [editForm] = Form.useForm<EditInviteForm>();

  const [detailVisible, setDetailVisible] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailCode, setDetailCode] = useState<InviteCode | null>(null);
  const [redemptions, setRedemptions] = useState<InviteRedemption[]>([]);

  useEffect(() => {
    let active = true;
    adminApi
      .listInvites({
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (active) setItems(res.items ?? []);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载邀请码列表失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [page, reloadTick]);

  const triggerReload = useCallback((resetPage = false) => {
    setLoading(true);
    if (resetPage) setPage(1);
    setReloadTick((n) => n + 1);
  }, []);

  const copyText = async (text: string, label = '已复制') => {
    try {
      await navigator.clipboard.writeText(text);
      Message.success(label);
    } catch {
      Message.error('复制失败');
    }
  };

  const openCreateModal = () => {
    setCreateCount(1);
    createForm.resetFields();
    createForm.setFieldsValue({ count: 1, prefix: 'YUKI' });
    setCreateVisible(true);
  };

  const handleCreate = async () => {
    const values = await createForm.validate();
    setCreating(true);
    try {
      const res = await adminApi.createInvites({
        count: values.count || 1,
        code: (values.count || 1) === 1 ? values.code?.trim() || undefined : undefined,
        prefix: values.prefix?.trim() || undefined,
        max_uses: values.max_uses ?? null,
        expires_at: values.expires_at ? new Date(values.expires_at).toISOString() : null,
        note: values.note?.trim() || undefined,
      });
      setCreateVisible(false);
      const created = res.items ?? [];
      if (created.length > 1) {
        setGeneratedCodes(created);
      } else if (created.length === 1) {
        Message.success(`已生成邀请码 ${created[0].code}`);
      }
      triggerReload(true);
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '生成邀请码失败');
    } finally {
      setCreating(false);
    }
  };

  const openEditModal = (invite: InviteCode) => {
    setEditing(invite);
    editForm.setFieldsValue({
      note: invite.note,
      max_uses: invite.max_uses ?? undefined,
      expires_at: invite.expires_at ?? undefined,
      disabled: invite.disabled,
    });
  };

  const handleSaveEdit = async () => {
    if (!editing) return;
    const values = await editForm.validate();
    setSavingEdit(true);
    try {
      await adminApi.updateInvite(editing.id, {
        note: values.note?.trim() ?? '',
        max_uses: values.max_uses ?? null,
        expires_at: values.expires_at ? new Date(values.expires_at).toISOString() : null,
        disabled: values.disabled,
      });
      Message.success('已保存');
      setEditing(null);
      triggerReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '更新邀请码失败');
    } finally {
      setSavingEdit(false);
    }
  };

  const handleToggleDisabled = (invite: InviteCode) => {
    const nextDisabled = !invite.disabled;
    Modal.confirm({
      title: nextDisabled ? `禁用邀请码 · ${invite.code}` : `启用邀请码 · ${invite.code}`,
      content: nextDisabled
        ? '禁用后该邀请码将无法用于新用户注册，已注册用户不受影响。'
        : '启用后新用户可继续使用该邀请码注册账号。',
      okText: '确认',
      cancelText: '取消',
      okButtonProps: nextDisabled ? { status: 'danger' } : undefined,
      onOk: async () => {
        try {
          await adminApi.updateInvite(invite.id, { disabled: nextDisabled });
          Message.success(nextDisabled ? '已禁用' : '已启用');
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '操作失败');
        }
      },
    });
  };

  const handleDelete = (invite: InviteCode) => {
    Modal.confirm({
      title: `删除邀请码 · ${invite.code}`,
      content: '删除后该邀请码将永久移除且无法恢复，核销历史也将不再关联此记录。',
      okText: '确认删除',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        try {
          await adminApi.deleteInvite(invite.id);
          Message.success('已删除');
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '删除失败');
        }
      },
    });
  };

  const openDetailDrawer = async (invite: InviteCode) => {
    setDetailCode(invite);
    setRedemptions([]);
    setDetailVisible(true);
    setDetailLoading(true);
    try {
      const res = await adminApi.getInvite(invite.id);
      setDetailCode(res.invite_code);
      setRedemptions(res.redemptions ?? []);
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '加载核销记录失败');
    } finally {
      setDetailLoading(false);
    }
  };

  const columns: TableColumnProps<InviteCode>[] = [
    {
      title: '邀请码',
      dataIndex: 'code',
      width: 220,
      render: (code: string) => (
        <Space size={4}>
          <span className="font-mono text-sm font-medium">{code}</span>
          <Button
            type="text"
            size="mini"
            icon={<IconCopy />}
            onClick={() => void copyText(code, '已复制邀请码')}
          />
        </Space>
      ),
    },
    {
      title: '状态',
      width: 100,
      render: (_, record) => {
        const meta = getInviteStatusMeta(record);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '核销进度',
      width: 130,
      render: (_, record) =>
        record.max_uses != null
          ? `${record.used_count} / ${record.max_uses} 次`
          : `${record.used_count} / 不限`,
    },
    {
      title: '备注',
      dataIndex: 'note',
      width: 200,
      render: (val: string) => val || '—',
    },
    {
      title: '过期时间',
      dataIndex: 'expires_at',
      width: 180,
      render: (val?: string | null) => (val ? formatDateTime(val) : '永久有效'),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      width: 180,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '操作',
      width: 230,
      fixed: 'right',
      render: (_, record) => (
        <Space size={2}>
          <Button type="text" size="small" onClick={() => void openDetailDrawer(record)}>
            核销记录
          </Button>
          <Button
            type="text"
            size="small"
            icon={<IconEdit />}
            onClick={() => openEditModal(record)}
          >
            编辑
          </Button>
          <Button
            type="text"
            size="small"
            status={record.disabled ? 'success' : 'warning'}
            onClick={() => handleToggleDisabled(record)}
          >
            {record.disabled ? '启用' : '禁用'}
          </Button>
          <Button
            type="text"
            size="small"
            status="danger"
            icon={<IconDelete />}
            onClick={() => handleDelete(record)}
          />
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">邀请码管理</h1>
        <Space>
          <Button icon={<IconRefresh />} loading={loading} onClick={() => triggerReload()}>
            刷新
          </Button>
          <Button type="primary" icon={<IconPlus />} onClick={openCreateModal}>
            生成邀请码
          </Button>
        </Space>
      </div>

      <Card>
        <Table
          rowKey="id"
          loading={loading}
          columns={columns}
          data={items}
          scroll={{ x: 1180 }}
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

      <Modal
        title="生成邀请码"
        visible={createVisible}
        confirmLoading={creating}
        onOk={() => void handleCreate()}
        onCancel={() => setCreateVisible(false)}
        okText="生成"
      >
        <Form<CreateInviteForm> form={createForm} layout="vertical">
          <Form.Item
            label="生成数量"
            field="count"
            rules={[{ required: true, type: 'number', min: 1, max: 100, message: '范围为 1 至 100' }]}
          >
            <InputNumber
              min={1}
              max={100}
              suffix="个"
              style={{ width: '100%' }}
              onChange={(val) => setCreateCount(typeof val === 'number' ? val : 1)}
            />
          </Form.Item>

          {createCount === 1 ? (
            <Form.Item label="自定义邀请码" field="code">
              <Input placeholder="留空自动生成" allowClear />
            </Form.Item>
          ) : null}

          <Form.Item label="前缀" field="prefix">
            <Input placeholder="如 YUKI-BETA" allowClear />
          </Form.Item>

          <Form.Item label="最大使用次数" field="max_uses">
            <InputNumber min={1} placeholder="不限" suffix="次" style={{ width: '100%' }} />
          </Form.Item>

          <Form.Item label="过期时间" field="expires_at">
            <DatePicker showTime placeholder="永久有效" style={{ width: '100%' }} />
          </Form.Item>

          <Form.Item label="备注" field="note">
            <Input placeholder="如 首批内测用户" allowClear />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={`已生成 ${generatedCodes.length} 个邀请码`}
        visible={generatedCodes.length > 0}
        onCancel={() => setGeneratedCodes([])}
        footer={
          <Space>
            <Button onClick={() => setGeneratedCodes([])}>关闭</Button>
            <Button
              type="primary"
              icon={<IconCopy />}
              onClick={() =>
                void copyText(
                  generatedCodes.map((item) => item.code).join('\n'),
                  '已复制全部邀请码',
                )
              }
            >
              复制全部
            </Button>
          </Space>
        }
      >
        <pre className="admin-mono-pre">{generatedCodes.map((c) => c.code).join('\n')}</pre>
      </Modal>

      <Modal
        title={editing ? `编辑邀请码 · ${editing.code}` : '编辑邀请码'}
        visible={editing !== null}
        confirmLoading={savingEdit}
        onOk={() => void handleSaveEdit()}
        onCancel={() => setEditing(null)}
        okText="保存"
      >
        <Form<EditInviteForm> form={editForm} layout="vertical">
          <Form.Item label="备注" field="note">
            <Input placeholder="可选备注" allowClear />
          </Form.Item>
          <Form.Item label="最大使用次数" field="max_uses">
            <InputNumber min={1} placeholder="不限" suffix="次" style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item label="过期时间" field="expires_at">
            <DatePicker showTime placeholder="永久有效" style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item label="禁用状态" field="disabled" triggerPropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title={detailCode ? `核销记录 · ${detailCode.code}` : '核销记录'}
        visible={detailVisible}
        width={600}
        footer={null}
        onCancel={() => setDetailVisible(false)}
      >
        {detailCode && (
          <>
            <Descriptions
              column={2}
              border
              data={[
                {
                  label: '状态',
                  value: (
                    <Tag color={getInviteStatusMeta(detailCode).color}>
                      {getInviteStatusMeta(detailCode).label}
                    </Tag>
                  ),
                },
                {
                  label: '核销进度',
                  value:
                    detailCode.max_uses != null
                      ? `${detailCode.used_count} / ${detailCode.max_uses} 次`
                      : `${detailCode.used_count} / 不限`,
                },
                {
                  label: '过期时间',
                  value: detailCode.expires_at ? formatDateTime(detailCode.expires_at) : '永久有效',
                },
                { label: '备注', value: detailCode.note || '—' },
              ]}
            />

            <div className="mt-4">
              <Table
                rowKey="id"
                loading={detailLoading}
                pagination={false}
                data={redemptions}
                columns={[
                  {
                    title: '用户名',
                    dataIndex: 'username',
                    render: (v?: string) => (v ? `@${v}` : '—'),
                  },
                  {
                    title: '邮箱',
                    dataIndex: 'email',
                    render: (v?: string) => v || '—',
                  },
                  {
                    title: '核销时间',
                    dataIndex: 'redeemed_at',
                    render: (v: string) => formatDateTime(v),
                  },
                ]}
              />
            </div>

            <DiagnosticSection
              items={[
                { label: '记录编号', value: detailCode.id },
                { label: '创建人编号', value: detailCode.created_by },
              ]}
            />
          </>
        )}
      </Drawer>
    </div>
  );
}

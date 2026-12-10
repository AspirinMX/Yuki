'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  Form,
  Input,
  Message,
  Modal,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconPlus, IconRefresh, IconSearch } from '@arco-design/web-react/icon';
import { useAdminSession } from '@/components/layout/admin-shell';
import { registerUsersInDirectory } from '@/hooks/use-user-directory';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatDateTime, ROLE_META, USER_STATUS_META } from '@/lib/formatters/labels';
import type { AdminAccount, AdminRole, User, UserStatus } from '@/lib/types/admin';

const PAGE_SIZE = 20;

export function UsersView() {
  const { currentUser } = useAdminSession();
  const isSuperAdmin = currentUser?.role === 'super_admin';
  const [activeTab, setActiveTab] = useState<'users' | 'admins'>('users');

  // End-users state
  const [users, setUsers] = useState<User[]>([]);
  const [userTotal, setUserTotal] = useState(0);
  const [userPage, setUserPage] = useState(1);
  const [userKeyword, setUserKeyword] = useState('');
  const [userLoading, setUserLoading] = useState(true);
  const [userReloadTick, setUserReloadTick] = useState(0);

  // Admins state
  const [admins, setAdmins] = useState<AdminAccount[]>([]);
  const [adminTotal, setAdminTotal] = useState(0);
  const [adminPage, setAdminPage] = useState(1);
  const [adminKeyword, setAdminKeyword] = useState('');
  const [adminLoading, setAdminLoading] = useState(false);
  const [adminReloadTick, setAdminReloadTick] = useState(0);

  // Create admin modal state
  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [form] = Form.useForm();

  useEffect(() => {
    let active = true;
    adminApi
      .listUsers({
        q: userKeyword.trim() || undefined,
        limit: PAGE_SIZE,
        offset: (userPage - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (!active) return;
        const list = res.items ?? [];
        registerUsersInDirectory(list);
        setUsers(list);
        setUserTotal(res.total ?? list.length);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载用户列表失败');
        }
      })
      .finally(() => {
        if (active) setUserLoading(false);
      });
    return () => {
      active = false;
    };
  }, [userKeyword, userPage, userReloadTick]);

  useEffect(() => {
    if (activeTab !== 'admins') return;
    let active = true;
    adminApi
      .listAdmins({
        q: adminKeyword.trim() || undefined,
        limit: PAGE_SIZE,
        offset: (adminPage - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (!active) return;
        const list = res.items ?? [];
        setAdmins(list);
        setAdminTotal(res.total ?? list.length);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载管理员列表失败');
        }
      })
      .finally(() => {
        if (active) setAdminLoading(false);
      });
    return () => {
      active = false;
    };
  }, [activeTab, adminKeyword, adminPage, adminReloadTick]);

  const triggerUserReload = useCallback(() => {
    setUserLoading(true);
    setUserReloadTick((n) => n + 1);
  }, []);

  const triggerAdminReload = useCallback(() => {
    setAdminLoading(true);
    setAdminReloadTick((n) => n + 1);
  }, []);

  const confirmUpdateUserStatus = (user: User, nextStatus: UserStatus) => {
    const name = user.display_name || user.username;
    const suspending = nextStatus === 'suspended';
    Modal.confirm({
      title: suspending ? `停用用户 · ${name}` : `恢复启用 · ${name}`,
      content: suspending
        ? '停用后该用户将被立即阻断 API 与 WebSocket 访问，但历史数据保留。'
        : '恢复后该用户可重新登录并使用全部助手功能。',
      okText: '确认',
      cancelText: '取消',
      okButtonProps: suspending ? { status: 'danger' } : undefined,
      onOk: async () => {
        try {
          await adminApi.updateUser(user.id, { status: nextStatus });
          Message.success('已更新');
          triggerUserReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '更新失败');
          throw err;
        }
      },
    });
  };

  const confirmUpdateAdmin = (
    admin: AdminAccount,
    patch: { role?: AdminRole; status?: UserStatus },
    title: string,
    content: string,
    danger: boolean,
  ) => {
    Modal.confirm({
      title,
      content,
      okText: '确认',
      cancelText: '取消',
      okButtonProps: danger ? { status: 'danger' } : undefined,
      onOk: async () => {
        try {
          await adminApi.updateAdmin(admin.id, patch);
          Message.success('已更新');
          triggerAdminReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '更新失败');
          throw err;
        }
      },
    });
  };

  const handleCreateAdmin = async () => {
    let values: {
      email: string;
      username: string;
      display_name?: string;
      password: string;
      role: AdminRole;
    };
    try {
      values = (await form.validate()) as typeof values;
    } catch {
      return;
    }
    setCreating(true);
    try {
      await adminApi.createAdmin({
        email: values.email.trim(),
        username: values.username.trim(),
        display_name: values.display_name?.trim() || undefined,
        password: values.password,
        role: values.role,
      });
      Message.success('已创建管理员账号');
      setCreateOpen(false);
      form.resetFields();
      triggerAdminReload();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '创建失败');
    } finally {
      setCreating(false);
    }
  };

  const userColumns: TableColumnProps<User>[] = [
    {
      title: '用户',
      dataIndex: 'display_name',
      width: 220,
      render: (_, record) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">
            {record.display_name || record.username}
          </span>
          <span className="text-xs text-[var(--color-text-3)]">@{record.username}</span>
        </div>
      ),
    },
    { title: '邮箱', dataIndex: 'email', width: 220 },
    {
      title: '账号状态',
      dataIndex: 'status',
      width: 110,
      render: (status: string) => {
        const meta = USER_STATUS_META[status] ?? { label: '正常', color: 'green' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '注册时间',
      dataIndex: 'created_at',
      width: 180,
      render: (val: string) => <span className="tabular-nums">{formatDateTime(val)}</span>,
    },
    {
      title: '操作',
      width: 140,
      fixed: 'right',
      render: (_, record) => {
        const isSuspended = record.status === 'suspended';
        return (
          <Button
            type="text"
            size="small"
            status={isSuspended ? 'success' : 'danger'}
            onClick={() => confirmUpdateUserStatus(record, isSuspended ? 'active' : 'suspended')}
          >
            {isSuspended ? '恢复启用' : '停用账号'}
          </Button>
        );
      },
    },
  ];

  const adminColumns: TableColumnProps<AdminAccount>[] = [
    {
      title: '管理员',
      dataIndex: 'display_name',
      width: 220,
      render: (_, record) => (
        <div className="flex flex-col">
          <span className="font-medium text-[var(--color-text-1)]">
            {record.display_name || record.username}
          </span>
          <span className="text-xs text-[var(--color-text-3)]">@{record.username}</span>
        </div>
      ),
    },
    { title: '邮箱', dataIndex: 'email', width: 220 },
    {
      title: '角色',
      dataIndex: 'role',
      width: 120,
      render: (role: string) => {
        const meta = ROLE_META[role] ?? { label: '管理员', color: 'arcoblue' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (status: string) => {
        const meta = USER_STATUS_META[status] ?? { label: '正常', color: 'green' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      width: 180,
      render: (val: string) => <span className="tabular-nums">{formatDateTime(val)}</span>,
    },
    {
      title: '操作',
      width: 210,
      fixed: 'right',
      render: (_, record) => {
        const isSelf = currentUser?.id === record.id;
        const isSuper = record.role === 'super_admin';
        const isSuspended = record.status === 'suspended';
        const name = record.display_name || record.username;

        if (!isSuperAdmin) {
          return <span className="text-xs text-[var(--color-text-3)]">仅超级管理员可调整</span>;
        }

        return (
          <Space size={4}>
            <Button
              type="text"
              size="small"
              disabled={isSelf}
              onClick={() =>
                confirmUpdateAdmin(
                  record,
                  { role: isSuper ? 'admin' : 'super_admin' },
                  isSuper ? `降级为普通管理员 · ${name}` : `设为超级管理员 · ${name}`,
                  isSuper
                    ? '降级后将无法创建或调整其他管理员账号。'
                    : '授予超级管理员后，该账号可创建、停用其他管理员账号。',
                  true,
                )
              }
            >
              {isSuper ? '降级角色' : '设为超管'}
            </Button>
            <Button
              type="text"
              size="small"
              status={isSuspended ? 'success' : 'danger'}
              disabled={isSelf}
              onClick={() =>
                confirmUpdateAdmin(
                  record,
                  { status: isSuspended ? 'active' : 'suspended' },
                  isSuspended ? `恢复启用管理员 · ${name}` : `停用管理员 · ${name}`,
                  isSuspended
                    ? '恢复后该管理员可重新登录后台。'
                    : '停用后该管理员会话将立即失效。',
                  !isSuspended,
                )
              }
            >
              {isSuspended ? '恢复启用' : '停用'}
            </Button>
          </Space>
        );
      },
    },
  ];

  return (
    <div className="space-y-4">
      <Card bordered={false} className="rounded-lg">
        <Tabs
          activeTab={activeTab}
          onChange={(key) => {
            const next = key as 'users' | 'admins';
            setActiveTab(next);
            if (next === 'admins') {
              setAdminLoading(true);
            }
          }}
        >
          <Tabs.TabPane key="users" title={`终端用户 (${userTotal})`}>
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3 pt-2">
              <Space>
                <Input.Search
                  allowClear
                  placeholder="搜索用户名、昵称或邮箱"
                  style={{ width: 280 }}
                  prefix={<IconSearch />}
                  onSearch={(val) => {
                    setUserLoading(true);
                    setUserPage(1);
                    setUserKeyword(val);
                  }}
                />
              </Space>
              <Button icon={<IconRefresh />} onClick={triggerUserReload} loading={userLoading}>
                刷新
              </Button>
            </div>
            <Table
              rowKey="id"
              columns={userColumns}
              data={users}
              loading={userLoading}
              border={false}
              scroll={{ x: 'max(100%, 860px)' }}
              pagination={{
                total: userTotal,
                current: userPage,
                pageSize: PAGE_SIZE,
                showTotal: (t) => `共 ${t} 位用户`,
                onChange: (next) => {
                  setUserLoading(true);
                  setUserPage(next);
                },
              }}
            />
          </Tabs.TabPane>

          <Tabs.TabPane key="admins" title="管理员账号">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3 pt-2">
              <Space>
                <Input.Search
                  allowClear
                  placeholder="搜索管理员用户名或邮箱"
                  style={{ width: 280 }}
                  prefix={<IconSearch />}
                  onSearch={(val) => {
                    setAdminLoading(true);
                    setAdminPage(1);
                    setAdminKeyword(val);
                  }}
                />
              </Space>
              <Space>
                {isSuperAdmin ? (
                  <Button
                    type="primary"
                    icon={<IconPlus />}
                    onClick={() => {
                      form.resetFields();
                      form.setFieldValue('role', 'admin');
                      setCreateOpen(true);
                    }}
                  >
                    新增管理员
                  </Button>
                ) : null}
                <Button icon={<IconRefresh />} onClick={triggerAdminReload} loading={adminLoading}>
                  刷新
                </Button>
              </Space>
            </div>
            <Table
              rowKey="id"
              columns={adminColumns}
              data={admins}
              loading={adminLoading}
              border={false}
              scroll={{ x: 'max(100%, 960px)' }}
              pagination={{
                total: adminTotal,
                current: adminPage,
                pageSize: PAGE_SIZE,
                showTotal: (t) => `共 ${t} 位管理员`,
                onChange: (next) => {
                  setAdminLoading(true);
                  setAdminPage(next);
                },
              }}
            />
          </Tabs.TabPane>
        </Tabs>
      </Card>

      <Modal
        title="新增管理员账号"
        visible={createOpen}
        confirmLoading={creating}
        okText="创建"
        cancelText="取消"
        onOk={() => void handleCreateAdmin()}
        onCancel={() => {
          if (!creating) setCreateOpen(false);
        }}
      >
        <Form form={form} layout="vertical" autoComplete="off">
          <Form.Item
            label="邮箱"
            field="email"
            rules={[
              { required: true, message: '请输入管理员邮箱' },
              { type: 'email', message: '请输入有效的邮箱格式' },
            ]}
          >
            <Input placeholder="ops@example.com" />
          </Form.Item>
          <Form.Item
            label="用户名"
            field="username"
            rules={[
              { required: true, message: '请输入用户名' },
              { minLength: 2, message: '用户名至少 2 个字符' },
            ]}
          >
            <Input placeholder="ops_admin" />
          </Form.Item>
          <Form.Item label="显示名称" field="display_name">
            <Input placeholder="运营管理员（选填）" />
          </Form.Item>
          <Form.Item
            label="初始密码"
            field="password"
            rules={[
              { required: true, message: '请输入初始密码' },
              { minLength: 8, message: '管理员密码至少 8 位' },
            ]}
          >
            <Input.Password placeholder="至少 8 位密码" />
          </Form.Item>
          <Form.Item
            label="角色"
            field="role"
            initialValue="admin"
            rules={[{ required: true, message: '请选择角色' }]}
          >
            <Select
              options={[
                { label: '管理员', value: 'admin' },
                { label: '超级管理员', value: 'super_admin' },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
}

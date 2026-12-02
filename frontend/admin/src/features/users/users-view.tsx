'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  Input,
  Message,
  Modal,
  Space,
  Table,
  Tag,
  type TableColumnProps,
} from '@arco-design/web-react';
import { IconRefresh, IconSearch } from '@arco-design/web-react/icon';
import { useAdminSession } from '@/components/layout/admin-shell';
import { registerUsersInDirectory } from '@/hooks/use-user-directory';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatDateTime, ROLE_META, USER_STATUS_META } from '@/lib/formatters/labels';
import type { User, UserRole, UserStatus } from '@/lib/types/admin';

const PAGE_SIZE = 20;

export function UsersView() {
  const { currentUser } = useAdminSession();
  const [items, setItems] = useState<User[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [keyword, setKeyword] = useState('');
  const [loading, setLoading] = useState(true);
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    let active = true;
    adminApi
      .listUsers({
        q: keyword.trim() || undefined,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      })
      .then((res) => {
        if (!active) return;
        const list = res.items ?? [];
        registerUsersInDirectory(list);
        setItems(list);
        setTotal(res.total ?? list.length);
      })
      .catch((err) => {
        if (active) {
          Message.error(err instanceof ApiError ? err.message : '加载用户列表失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [keyword, page, reloadTick]);

  const triggerReload = useCallback(() => {
    setLoading(true);
    setReloadTick((n) => n + 1);
  }, []);

  const confirmUpdateUser = (
    user: User,
    patch: { role?: UserRole; status?: UserStatus },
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
          await adminApi.updateUser(user.id, patch);
          Message.success('已更新');
          triggerReload();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '更新失败');
        }
      },
    });
  };

  const columns: TableColumnProps<User>[] = [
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
    {
      title: '邮箱',
      dataIndex: 'email',
      width: 220,
    },
    {
      title: '角色',
      dataIndex: 'role',
      width: 110,
      render: (role: string) => {
        const meta = ROLE_META[role] ?? { label: '普通用户', color: 'gray' };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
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
      title: '邀请码来源',
      dataIndex: 'invited_by_code',
      width: 160,
      render: (code?: string) => (code ? <span className="font-mono text-xs">{code}</span> : '—'),
    },
    {
      title: '注册时间',
      dataIndex: 'created_at',
      width: 180,
      render: (val: string) => formatDateTime(val),
    },
    {
      title: '操作',
      width: 200,
      fixed: 'right',
      render: (_, record) => {
        const isSelf = currentUser?.id === record.id;
        const isAdmin = record.role === 'admin';
        const isSuspended = record.status === 'suspended';
        const name = record.display_name || record.username;

        return (
          <Space size={4}>
            <Button
              type="text"
              size="small"
              disabled={isSelf}
              onClick={() =>
                confirmUpdateUser(
                  record,
                  { role: isAdmin ? 'user' : 'admin' },
                  isAdmin ? `取消管理员权限 · ${name}` : `设为管理员 · ${name}`,
                  isAdmin
                    ? '取消后该账号将无法访问管理后台，普通用户功能不受影响。'
                    : '授予管理员权限后，该账号可访问管理后台并修改全站配置与风控策略。',
                  true,
                )
              }
            >
              {isAdmin ? '取消管理员' : '设为管理员'}
            </Button>

            <Button
              type="text"
              size="small"
              status={isSuspended ? 'success' : 'danger'}
              disabled={isSelf}
              onClick={() =>
                confirmUpdateUser(
                  record,
                  { status: isSuspended ? 'active' : 'suspended' },
                  isSuspended ? `恢复账号 · ${name}` : `停用账号 · ${name}`,
                  isSuspended
                    ? '恢复后该用户可立即重新登录并使用助手服务。'
                    : '停用后该用户将被限制访问且无法继续使用助手，可随时恢复。',
                  !isSuspended,
                )
              }
            >
              {isSuspended ? '恢复' : '停用'}
            </Button>
          </Space>
        );
      },
    },
  ];

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">用户管理</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={triggerReload}>
          刷新
        </Button>
      </div>

      <Card>
        <div className="admin-filter-bar">
          <Input.Search
            allowClear
            placeholder="搜索昵称、用户名或邮箱"
            prefix={<IconSearch />}
            style={{ width: 320 }}
            onSearch={(val) => {
              setLoading(true);
              setPage(1);
              setKeyword(val);
            }}
            onClear={() => {
              setLoading(true);
              setPage(1);
              setKeyword('');
            }}
          />
          <span className="text-xs text-[var(--color-text-3)]">共 {total} 位用户</span>
        </div>

        <Table
          rowKey="id"
          loading={loading}
          columns={columns}
          data={items}
          scroll={{ x: 1120 }}
          pagination={{
            current: page,
            pageSize: PAGE_SIZE,
            total,
            showTotal: true,
            onChange: (next) => {
              setLoading(true);
              setPage(next);
            },
          }}
        />
      </Card>
    </div>
  );
}

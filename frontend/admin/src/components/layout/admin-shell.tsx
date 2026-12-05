'use client';

import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import Image from 'next/image';
import { usePathname, useRouter } from 'next/navigation';
import {
  Avatar,
  Breadcrumb,
  Button,
  Dropdown,
  Layout,
  Menu,
  Message,
  Result,
  Spin,
} from '@arco-design/web-react';
import {
  IconCloud,
  IconDashboard,
  IconFile,
  IconIdcard,
  IconMenuFold,
  IconMenuUnfold,
  IconPoweroff,
  IconRobot,
  IconSafe,
  IconSettings,
  IconThunderbolt,
  IconTool,
  IconUser,
  IconUserGroup,
} from '@arco-design/web-react/icon';
import { authApi } from '@/lib/api/admin';
import { registerUnauthorizedHandler } from '@/lib/api/client';
import type { User } from '@/lib/types/admin';

interface AdminSessionContextValue {
  currentUser: User | null;
}

const AdminSessionContext = createContext<AdminSessionContextValue>({ currentUser: null });

export function useAdminSession() {
  return useContext(AdminSessionContext);
}

interface NavItem {
  key: string;
  label: string;
  group: string;
  icon: ReactNode;
}

const NAV_ITEMS: NavItem[] = [
  { key: '/', label: '运营总览', group: '概览', icon: <IconDashboard /> },
  { key: '/users', label: '用户管理', group: '账号准入', icon: <IconUserGroup /> },
  { key: '/invites', label: '邀请码管理', group: '账号准入', icon: <IconIdcard /> },
  { key: '/templates', label: '助手模板', group: '助手与运行', icon: <IconRobot /> },
  { key: '/runs', label: '运行记录', group: '助手与运行', icon: <IconThunderbolt /> },
  { key: '/tool-calls', label: '工具审核', group: '助手与运行', icon: <IconTool /> },
  { key: '/risk-policies', label: '风控策略', group: '安全与配置', icon: <IconSafe /> },
  { key: '/audit-logs', label: '安全审计', group: '安全与配置', icon: <IconFile /> },
  { key: '/providers', label: '模型与服务商', group: '安全与配置', icon: <IconCloud /> },
  { key: '/settings', label: '系统参数', group: '安全与配置', icon: <IconSettings /> },
];

const NAV_GROUPS = ['概览', '账号准入', '助手与运行', '安全与配置'];

export function AdminShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const [collapsed, setCollapsed] = useState(false);
  const [currentUser, setCurrentUser] = useState<User | null>(null);
  const [checking, setChecking] = useState(true);
  const [forbidden, setForbidden] = useState(false);

  useEffect(() => {
    registerUnauthorizedHandler(() => {
      const next = pathname && pathname !== '/' ? `?next=${encodeURIComponent(pathname)}` : '';
      router.replace(`/login${next}`);
    });
    return () => registerUnauthorizedHandler(null);
  }, [pathname, router]);

  useEffect(() => {
    let active = true;
    authApi
      .me()
      .then((res) => {
        if (!active) return;
        if (res.user?.role !== 'admin') {
          setForbidden(true);
          return;
        }
        setCurrentUser(res.user);
      })
      .catch((err: { status?: number }) => {
        if (!active) return;
        if (err?.status === 403) {
          setForbidden(true);
          return;
        }
        const next = pathname && pathname !== '/' ? `?next=${encodeURIComponent(pathname)}` : '';
        router.replace(`/login${next}`);
      })
      .finally(() => {
        if (active) setChecking(false);
      });
    return () => {
      active = false;
    };
  }, [pathname, router]);

  const activeNav = useMemo(() => {
    const exact = NAV_ITEMS.find((item) => item.key === pathname);
    if (exact) return exact;
    return (
      NAV_ITEMS.find((item) => item.key !== '/' && pathname.startsWith(`${item.key}/`)) ??
      NAV_ITEMS[0]
    );
  }, [pathname]);

  const handleLogout = async () => {
    await authApi.logout().catch(() => undefined);
    Message.success('已退出登录');
    router.replace('/login');
  };

  if (checking) {
    return (
      <div className="flex h-screen w-full items-center justify-center bg-[var(--admin-bg-canvas)]">
        <Spin size={28} />
      </div>
    );
  }

  if (forbidden) {
    return (
      <div className="flex h-screen w-full items-center justify-center bg-[var(--admin-bg-canvas)]">
        <Result
          status="403"
          title="无权访问管理后台"
          subTitle="当前账号无管理后台访问权限，请使用管理员账号登录。"
          extra={
            <Button type="primary" onClick={handleLogout}>
              切换账号
            </Button>
          }
        />
      </div>
    );
  }

  if (!currentUser) {
    return null;
  }

  const displayName = currentUser.display_name?.trim() || currentUser.username || '管理员';

  return (
    <AdminSessionContext.Provider value={{ currentUser }}>
      <Layout style={{ minHeight: '100vh' }}>
        <Layout.Sider
          collapsed={collapsed}
          collapsible
          trigger={null}
          width={220}
          collapsedWidth={64}
          style={{
            borderRight: '1px solid var(--admin-border-subtle)',
            background: '#ffffff',
            position: 'sticky',
            top: 0,
            height: '100vh',
            overflow: 'auto',
          }}
        >
          <div
            className="flex h-14 items-center gap-2.5 border-b border-[var(--admin-border-subtle)] px-4"
            style={{ justifyContent: collapsed ? 'center' : 'flex-start' }}
          >
            <Image
              src="/logo.svg"
              alt="Yuki"
              width={28}
              height={28}
              unoptimized
              className="h-7 w-7 shrink-0 rounded-md object-cover"
            />
            {!collapsed && (
              <span className="truncate text-[15px] font-semibold text-[var(--color-text-1)]">
                Yuki 管理后台
              </span>
            )}
          </div>

          <Menu
            selectedKeys={[activeNav.key]}
            style={{
              width: '100%',
              padding: '8px 0',
              margin: collapsed ? '0 auto' : undefined,
            }}
            onClickMenuItem={(key) => {
              router.push(key);
            }}
          >
            {NAV_GROUPS.map((group) => {
              const items = NAV_ITEMS.filter((item) => item.group === group);
              if (collapsed) {
                return items.map((item) => (
                  <Menu.Item key={item.key}>
                    {item.icon}
                    {item.label}
                  </Menu.Item>
                ));
              }
              return (
                <Menu.ItemGroup key={group} title={group}>
                  {items.map((item) => (
                    <Menu.Item key={item.key}>
                      {item.icon}
                      {item.label}
                    </Menu.Item>
                  ))}
                </Menu.ItemGroup>
              );
            })}
          </Menu>
        </Layout.Sider>

        <Layout style={{ minWidth: 0 }}>
          <Layout.Header
            style={{
              height: 56,
              padding: '0 24px',
              background: '#ffffff',
              borderBottom: '1px solid var(--admin-border-subtle)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              position: 'sticky',
              top: 0,
              zIndex: 10,
            }}
          >
            <div className="flex items-center gap-3">
              <Button
                type="text"
                size="small"
                icon={collapsed ? <IconMenuUnfold /> : <IconMenuFold />}
                onClick={() => setCollapsed((prev) => !prev)}
              />
              <Breadcrumb>
                <Breadcrumb.Item>{activeNav.group}</Breadcrumb.Item>
                <Breadcrumb.Item>{activeNav.label}</Breadcrumb.Item>
              </Breadcrumb>
            </div>

            <Dropdown
              position="br"
              droplist={
                <Menu
                  onClickMenuItem={(key) => {
                    if (key === 'logout') {
                      void handleLogout();
                    }
                  }}
                >
                  <Menu.Item key="logout">
                    <IconPoweroff style={{ marginRight: 8 }} />
                    退出登录
                  </Menu.Item>
                </Menu>
              }
            >
              <Button type="text" className="flex items-center gap-2">
                <Avatar size={26} style={{ backgroundColor: 'rgb(var(--arcoblue-6))' }}>
                  <IconUser />
                </Avatar>
                <span className="text-sm text-[var(--color-text-1)]">{displayName}</span>
              </Button>
            </Dropdown>
          </Layout.Header>

          <Layout.Content
            style={{
              padding: 24,
              background: 'var(--admin-bg-canvas)',
              minHeight: 'calc(100vh - 56px)',
            }}
          >
            <div className="mx-auto max-w-[1440px]">{children}</div>
          </Layout.Content>
        </Layout>
      </Layout>
    </AdminSessionContext.Provider>
  );
}

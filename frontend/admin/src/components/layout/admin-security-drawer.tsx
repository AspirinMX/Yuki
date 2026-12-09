'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Divider,
  Drawer,
  Form,
  Input,
  List,
  Message,
  Modal,
  Space,
  Tag,
  Typography,
} from '@arco-design/web-react';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatDateTime } from '@/lib/formatters/labels';
import type { AdminAccount, AdminSessionItem, TOTPSetupResult } from '@/lib/types/admin';

interface AdminSecurityDrawerProps {
  visible: boolean;
  admin: AdminAccount;
  onClose: () => void;
  onAdminUpdated: (patch: Partial<AdminAccount>) => void;
}

export function AdminSecurityDrawer({
  visible,
  admin,
  onClose,
  onAdminUpdated,
}: AdminSecurityDrawerProps) {
  const [pwdForm] = Form.useForm();
  const [savingPwd, setSavingPwd] = useState(false);

  const [totpSetup, setTotpSetup] = useState<TOTPSetupResult | null>(null);
  const [totpCode, setTotpCode] = useState('');
  const [disablePwd, setDisablePwd] = useState('');
  const [disableCode, setDisableCode] = useState('');
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);
  const [totpBusy, setTotpBusy] = useState(false);

  const [sessions, setSessions] = useState<AdminSessionItem[]>([]);
  const [sessionsLoading, setSessionsLoading] = useState(false);

  const loadSessions = useCallback(() => {
    setSessionsLoading(true);
    adminApi
      .listMySessions()
      .then((res) => setSessions(res.items ?? []))
      .catch(() => undefined)
      .finally(() => setSessionsLoading(false));
  }, []);

  useEffect(() => {
    if (!visible) return;
    let active = true;
    adminApi
      .listMySessions()
      .then((res) => {
        if (active) setSessions(res.items ?? []);
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [visible]);

  const handleChangePassword = async () => {
    let values: { current_password: string; new_password: string };
    try {
      values = (await pwdForm.validate()) as typeof values;
    } catch {
      return;
    }
    setSavingPwd(true);
    try {
      await adminApi.changeMyPassword(values.current_password, values.new_password);
      Message.success('密码已修改，其他会话已自动下线');
      pwdForm.resetFields();
      loadSessions();
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '修改密码失败');
    } finally {
      setSavingPwd(false);
    }
  };

  const handleStartTotp = async () => {
    setTotpBusy(true);
    try {
      const res = await adminApi.setupMyTotp();
      setTotpSetup(res);
      setTotpCode('');
      setRecoveryCodes(null);
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '初始化两步验证失败');
    } finally {
      setTotpBusy(false);
    }
  };

  const handleEnableTotp = async () => {
    if (!totpCode.trim()) {
      Message.warning('请输入身份验证器中的 6 位动态码');
      return;
    }
    setTotpBusy(true);
    try {
      const res = await adminApi.enableMyTotp(totpCode.trim());
      setRecoveryCodes(res.recovery_codes ?? []);
      setTotpSetup(null);
      setTotpCode('');
      onAdminUpdated({ totp_enabled: true });
      Message.success('已开启两步验证，请妥善保存恢复码');
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '验证码无效');
    } finally {
      setTotpBusy(false);
    }
  };

  const handleDisableTotp = async () => {
    if (!disablePwd || !disableCode.trim()) {
      Message.warning('请输入当前密码与动态验证码');
      return;
    }
    setTotpBusy(true);
    try {
      await adminApi.disableMyTotp(disablePwd, disableCode.trim());
      setDisablePwd('');
      setDisableCode('');
      setRecoveryCodes(null);
      onAdminUpdated({ totp_enabled: false });
      Message.success('已关闭两步验证');
    } catch (err) {
      Message.error(err instanceof ApiError ? err.message : '关闭失败，请核对密码与验证码');
    } finally {
      setTotpBusy(false);
    }
  };

  const handleRevokeSession = (session: AdminSessionItem) => {
    Modal.confirm({
      title: '下线该管理会话？',
      content: `设备：${session.device_name || '浏览器'}（${session.ip_address || '未知 IP'}）`,
      okText: '确认下线',
      cancelText: '取消',
      okButtonProps: { status: 'danger' },
      onOk: async () => {
        try {
          await adminApi.revokeMySession(session.id);
          Message.success('会话已下线');
          loadSessions();
        } catch (err) {
          Message.error(err instanceof ApiError ? err.message : '下线失败');
          throw err;
        }
      },
    });
  };

  return (
    <Drawer
      width={480}
      title="管理员账号安全"
      visible={visible}
      footer={null}
      onCancel={onClose}
    >
      <div className="space-y-5">
        <div>
          <div className="mb-2 flex items-center justify-between">
            <span className="font-medium text-[var(--color-text-1)]">两步验证（TOTP）</span>
            <Tag color={admin.totp_enabled ? 'green' : 'gray'}>
              {admin.totp_enabled ? '已开启' : '未开启'}
            </Tag>
          </div>

          {recoveryCodes ? (
            <Alert
              type="warning"
              title="请立即保存备用恢复码（仅展示一次）"
              content={
                <div className="mt-2 grid grid-cols-2 gap-1.5 font-mono text-xs">
                  {recoveryCodes.map((c) => (
                    <span key={c}>{c}</span>
                  ))}
                </div>
              }
            />
          ) : null}

          {!admin.totp_enabled ? (
            totpSetup ? (
              <div className="mt-3 space-y-3 rounded-md bg-[var(--color-fill-1)] p-3">
                <div className="text-xs text-[var(--color-text-2)]">
                  在身份验证器（Google Authenticator / 1Password / Authy）中手动添加以下密钥：
                </div>
                <Typography.Paragraph copyable style={{ marginBottom: 4, fontFamily: 'monospace' }}>
                  {totpSetup.secret}
                </Typography.Paragraph>
                <Input
                  placeholder="输入 6 位动态验证码完成绑定"
                  value={totpCode}
                  onChange={setTotpCode}
                />
                <Space>
                  <Button type="primary" loading={totpBusy} onClick={() => void handleEnableTotp()}>
                    确认开启
                  </Button>
                  <Button onClick={() => setTotpSetup(null)}>取消</Button>
                </Space>
              </div>
            ) : (
              <Button type="primary" loading={totpBusy} onClick={() => void handleStartTotp()}>
                开启 TOTP 两步验证
              </Button>
            )
          ) : (
            <div className="mt-3 space-y-2 rounded-md bg-[var(--color-fill-1)] p-3">
              <Input.Password
                placeholder="输入当前登录密码"
                value={disablePwd}
                onChange={setDisablePwd}
              />
              <Input
                placeholder="输入 6 位动态码或备用恢复码"
                value={disableCode}
                onChange={setDisableCode}
              />
              <Button status="danger" loading={totpBusy} onClick={() => void handleDisableTotp()}>
                关闭两步验证
              </Button>
            </div>
          )}
        </div>

        <Divider />

        <div>
          <div className="mb-3 font-medium text-[var(--color-text-1)]">修改登录密码</div>
          <Form form={pwdForm} layout="vertical" autoComplete="off">
            <Form.Item
              label="当前密码"
              field="current_password"
              rules={[{ required: true, message: '请输入当前密码' }]}
            >
              <Input.Password placeholder="输入当前密码" />
            </Form.Item>
            <Form.Item
              label="新密码"
              field="new_password"
              rules={[
                { required: true, message: '请输入新密码' },
                { minLength: 8, message: '管理员密码至少 8 位' },
              ]}
            >
              <Input.Password placeholder="至少 8 位新密码" />
            </Form.Item>
            <Button type="primary" loading={savingPwd} onClick={() => void handleChangePassword()}>
              更新密码
            </Button>
          </Form>
        </div>

        <Divider />

        <div>
          <div className="mb-2 flex items-center justify-between">
            <span className="font-medium text-[var(--color-text-1)]">活跃登录会话</span>
            <Button size="mini" onClick={loadSessions} loading={sessionsLoading}>
              刷新
            </Button>
          </div>
          <List
            size="small"
            bordered={false}
            loading={sessionsLoading}
            dataSource={sessions}
            render={(item) => (
              <List.Item
                key={item.id}
                actions={
                  item.is_current
                    ? [<Tag key="cur" color="arcoblue">当前会话</Tag>]
                    : [
                        <Button
                          key="kick"
                          type="text"
                          size="mini"
                          status="danger"
                          onClick={() => handleRevokeSession(item)}
                        >
                          下线
                        </Button>,
                      ]
                }
              >
                <List.Item.Meta
                  title={item.device_name || '管理后台浏览器'}
                  description={`${item.ip_address || '未知 IP'} · 最近活跃 ${formatDateTime(item.last_seen_at)}`}
                />
              </List.Item>
            )}
          />
        </div>
      </div>
    </Drawer>
  );
}

'use client';

import Image from 'next/image';
import { useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { Button, Card, Form, Input, Message } from '@arco-design/web-react';
import { IconLock, IconSafe, IconUser } from '@arco-design/web-react/icon';
import { authApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';

interface LoginFormValues {
  identifier: string;
  password: string;
}

export function LoginView() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const [form] = Form.useForm<LoginFormValues>();
  const [submitting, setSubmitting] = useState(false);
  const [mfaToken, setMfaToken] = useState<string | null>(null);
  const [mfaCode, setMfaCode] = useState('');

  const navigateAfterLogin = () => {
    const next = searchParams.get('next');
    const safeTarget = next && next.startsWith('/') && !next.startsWith('//') ? next : '/';
    router.replace(safeTarget);
  };

  const handleSubmit = async (values: LoginFormValues) => {
    setSubmitting(true);
    try {
      const res = await authApi.login(values.identifier.trim(), values.password);
      if (res.mfa_required && res.mfa_token) {
        setMfaToken(res.mfa_token);
        setMfaCode('');
        Message.info('请输入两步验证动态码或恢复码');
        return;
      }
      Message.success('登录成功');
      navigateAfterLogin();
    } catch (err) {
      const msg = err instanceof ApiError ? err.message : '登录失败，请稍后重试';
      Message.error(msg);
    } finally {
      setSubmitting(false);
    }
  };

  const handleVerifyMfa = async () => {
    if (!mfaToken || !mfaCode.trim()) {
      Message.warning('请输入 6 位动态验证码或恢复码');
      return;
    }
    setSubmitting(true);
    try {
      await authApi.verifyMfa(mfaToken, mfaCode.trim());
      Message.success('验证通过，欢迎回来');
      navigateAfterLogin();
    } catch (err) {
      const msg = err instanceof ApiError ? err.message : '验证码错误，请重试';
      Message.error(msg);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--admin-bg-canvas)] px-4">
      <Card
        style={{
          width: 400,
          borderRadius: 8,
          boxShadow: '0 4px 20px rgba(0, 0, 0, 0.06)',
        }}
        bodyStyle={{ padding: '32px 28px' }}
      >
        <div className="mb-7 flex flex-col items-center gap-3">
          <Image
            src="/logo.svg"
            alt="Yuki"
            width={44}
            height={44}
            unoptimized
            className="h-11 w-11 rounded-[10px] object-cover"
          />
          <h1 className="m-0 text-xl font-semibold text-[var(--color-text-1)]">Yuki 管理后台</h1>
        </div>

        {mfaToken ? (
          <div className="space-y-4">
            <div className="text-sm text-[var(--color-text-2)]">
              该管理员账号已开启两步验证，请输入身份验证器中的 6 位动态码或备用恢复码。
            </div>
            <Input
              prefix={<IconSafe />}
              placeholder="6 位验证码或 XXXXX-XXXXX"
              size="large"
              value={mfaCode}
              onChange={setMfaCode}
              onPressEnter={() => void handleVerifyMfa()}
            />
            <Button
              type="primary"
              size="large"
              long
              loading={submitting}
              onClick={() => void handleVerifyMfa()}
            >
              验证并登录
            </Button>
            <Button
              type="text"
              long
              disabled={submitting}
              onClick={() => {
                setMfaToken(null);
                setMfaCode('');
              }}
            >
              返回账号密码登录
            </Button>
          </div>
        ) : (
          <Form<LoginFormValues>
            form={form}
            layout="vertical"
            onSubmit={handleSubmit}
            autoComplete="off"
          >
            <Form.Item
              label="管理员账号"
              field="identifier"
              rules={[{ required: true, message: '请输入用户名或邮箱' }]}
            >
              <Input
                prefix={<IconUser />}
                placeholder="用户名或邮箱"
                size="large"
                allowClear
              />
            </Form.Item>

            <Form.Item
              label="登录密码"
              field="password"
              rules={[{ required: true, message: '请输入密码' }]}
            >
              <Input.Password
                prefix={<IconLock />}
                placeholder="请输入密码"
                size="large"
              />
            </Form.Item>

            <Form.Item style={{ marginBottom: 0, marginTop: 24 }}>
              <Button type="primary" htmlType="submit" size="large" long loading={submitting}>
                登录
              </Button>
            </Form.Item>
          </Form>
        )}
      </Card>
    </div>
  );
}

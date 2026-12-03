'use client';

import Image from 'next/image';
import { useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { Button, Card, Form, Input, Message } from '@arco-design/web-react';
import { IconLock, IconUser } from '@arco-design/web-react/icon';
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

  const handleSubmit = async (values: LoginFormValues) => {
    setSubmitting(true);
    try {
      await authApi.login(values.identifier.trim(), values.password);
      Message.success('登录成功');
      const next = searchParams.get('next');
      const safeTarget = next && next.startsWith('/') && !next.startsWith('//') ? next : '/';
      router.replace(safeTarget);
    } catch (err) {
      const msg = err instanceof ApiError ? err.message : '登录失败，请稍后重试';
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
      </Card>
    </div>
  );
}

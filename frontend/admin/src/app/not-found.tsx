'use client';

import Link from 'next/link';
import { Button, Result } from '@arco-design/web-react';

export default function NotFoundPage() {
  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--admin-bg-canvas)]">
      <Result
        status="404"
        title="页面不存在"
        subTitle="该页面可能已被移动，或当前账号无权查看。"
        extra={
          <Link href="/">
            <Button type="primary">返回总览</Button>
          </Link>
        }
      />
    </div>
  );
}

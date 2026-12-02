import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { ArcoProvider } from '@/components/providers/arco-provider';
import './globals.css';

export const metadata: Metadata = {
  title: 'Yuki 管理后台',
  description: 'Yuki 平台运营与安全管理控制台',
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="zh-CN">
      <body>
        <ArcoProvider>{children}</ArcoProvider>
      </body>
    </html>
  );
}

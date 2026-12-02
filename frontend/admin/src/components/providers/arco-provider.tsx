'use client';

import '@arco-design/web-react/es/_util/react-19-adapter';
import '@arco-design/web-react/dist/css/arco.css';

import type { ReactNode } from 'react';
import { ConfigProvider } from '@arco-design/web-react';
import zhCN from '@arco-design/web-react/es/locale/zh-CN';

export function ArcoProvider({ children }: { children: ReactNode }) {
  return (
    <ConfigProvider
      locale={zhCN}
      componentConfig={{
        Card: { bordered: false },
        Table: { border: false },
        Modal: { focusLock: false },
        Drawer: { focusLock: false },
      }}
    >
      {children}
    </ConfigProvider>
  );
}

'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { Select, Spin } from '@arco-design/web-react';
import { adminApi } from '@/lib/api/admin';
import { formatUserLabel, registerUsersInDirectory } from '@/hooks/use-user-directory';
import type { User } from '@/lib/types/admin';

interface UserSelectProps {
  value?: string;
  onChange?: (userId: string | undefined, user?: User) => void;
  placeholder?: string;
  allowClear?: boolean;
  excludeIds?: string[];
  style?: React.CSSProperties;
}

export function UserSelect({
  value,
  onChange,
  placeholder = '按昵称、用户名或邮箱搜索',
  allowClear = true,
  excludeIds = [],
  style,
}: UserSelectProps) {
  const [options, setOptions] = useState<User[]>([]);
  const [loading, setLoading] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const fetchUsers = useCallback(async (keyword: string) => {
    setLoading(true);
    try {
      const res = await adminApi.listUsers({ q: keyword.trim(), limit: 20, offset: 0 });
      const items = res.items ?? [];
      registerUsersInDirectory(items);
      setOptions(items);
    } catch {
      setOptions([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    adminApi
      .listUsers({ limit: 20, offset: 0 })
      .then((res) => {
        if (!active) return;
        const items = res.items ?? [];
        registerUsersInDirectory(items);
        setOptions(items);
      })
      .catch(() => {
        if (active) setOptions([]);
      });
    return () => {
      active = false;
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  const handleSearch = (input: string) => {
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      fetchUsers(input);
    }, 250);
  };

  const excludeSet = new Set(excludeIds);
  const filtered = options.filter((u) => !excludeSet.has(u.id));

  return (
    <Select
      showSearch
      filterOption={false}
      allowClear={allowClear}
      placeholder={placeholder}
      value={value}
      style={style}
      onSearch={handleSearch}
      notFoundContent={loading ? <Spin size={16} /> : '未找到匹配用户'}
      onChange={(nextVal: string | undefined) => {
        const selected = options.find((u) => u.id === nextVal);
        onChange?.(nextVal, selected);
      }}
    >
      {filtered.map((user) => (
        <Select.Option key={user.id} value={user.id}>
          <div className="flex items-center justify-between gap-3">
            <span>{formatUserLabel(user)}</span>
            <span className="text-xs text-[var(--color-text-3)]">{user.email}</span>
          </div>
        </Select.Option>
      ))}
    </Select>
  );
}

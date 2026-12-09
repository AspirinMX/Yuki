'use client';

import { useCallback, useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  Card,
  Grid,
  Message,
  Progress,
  Result,
  Skeleton,
  Statistic,
} from '@arco-design/web-react';
import {
  IconCloud,
  IconDesktop,
  IconFile,
  IconIdcard,
  IconRefresh,
  IconRight,
  IconRobot,
  IconSafe,
  IconSettings,
  IconThunderbolt,
  IconTool,
  IconUserGroup,
} from '@arco-design/web-react/icon';
import { adminApi } from '@/lib/api/admin';
import { ApiError } from '@/lib/api/client';
import { formatPercent } from '@/lib/formatters/labels';
import type { AdminOverview } from '@/lib/types/admin';

const { Row, Col } = Grid;

const QUICK_ENTRIES = [
  { href: '/users', title: '用户管理', icon: <IconUserGroup /> },
  { href: '/credits', title: '额度管理', icon: <IconIdcard /> },
  { href: '/templates', title: '助手模板', icon: <IconRobot /> },
  { href: '/runs', title: '运行记录', icon: <IconThunderbolt /> },
  { href: '/tool-calls', title: '工具审核', icon: <IconTool /> },
  { href: '/desktops', title: '桌面实例', icon: <IconDesktop /> },
  { href: '/risk-policies', title: '风控策略', icon: <IconSafe /> },
  { href: '/audit-logs', title: '安全审计', icon: <IconFile /> },
  { href: '/providers', title: '模型与服务商', icon: <IconCloud /> },
  { href: '/settings', title: '系统参数', icon: <IconSettings /> },
];

export function OverviewView() {
  const router = useRouter();
  const [data, setData] = useState<AdminOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    let active = true;
    adminApi
      .getOverview()
      .then((res) => {
        if (active) {
          setData(res);
          setLoadError(false);
        }
      })
      .catch((err) => {
        if (active) {
          setLoadError(true);
          Message.error(err instanceof ApiError ? err.message : '加载概览数据失败');
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [reloadTick]);

  const handleRefresh = useCallback(() => {
    setLoading(true);
    setLoadError(false);
    setReloadTick((n) => n + 1);
  }, []);

  const cachePercent = Math.min(100, Math.max(0, Math.round((data?.avg_cache_hit_ratio ?? 0) * 100)));

  return (
    <div>
      <div className="admin-page-header">
        <h1 className="admin-page-title">运营总览</h1>
        <Button icon={<IconRefresh />} loading={loading} onClick={handleRefresh}>
          刷新
        </Button>
      </div>

      {loadError && !data ? (
        <Card>
          <Result
            status="error"
            title="概览数据加载失败"
            extra={
              <Button type="primary" onClick={handleRefresh}>
                重新加载
              </Button>
            }
          />
        </Card>
      ) : (
        <>
      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={6}>
          <Card hoverable onClick={() => router.push('/users')} style={{ cursor: 'pointer' }}>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <Statistic title="注册用户" value={data?.total_users ?? 0} suffix="人" groupSeparator styleValue={{ fontVariantNumeric: 'tabular-nums' }} />
              <div className="mt-2 text-xs text-[var(--color-text-3)] tabular-nums">
                活跃账号 {data?.active_users ?? 0} 人
              </div>
            </Skeleton>
          </Card>
        </Col>

        <Col xs={24} sm={12} lg={6}>
          <Card hoverable onClick={() => router.push('/credits')} style={{ cursor: 'pointer' }}>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <Statistic
                title="平台额度"
                value={data?.total_credits ?? 0}
                suffix="点"
                groupSeparator
                styleValue={{ fontVariantNumeric: 'tabular-nums' }}
              />
              <div className="mt-2 text-xs text-[var(--color-text-3)] tabular-nums">
                冻结账户 {data?.frozen_credit_accounts ?? 0} 个
              </div>
            </Skeleton>
          </Card>
        </Col>

        <Col xs={24} sm={12} lg={6}>
          <Card>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <Statistic
                title="用户助手总数"
                value={data?.total_assistants ?? 0}
                suffix="个"
                groupSeparator
                styleValue={{ fontVariantNumeric: 'tabular-nums' }}
              />
            </Skeleton>
          </Card>
        </Col>

        <Col xs={24} sm={12} lg={6}>
          <Card hoverable onClick={() => router.push('/runs?status=running')} style={{ cursor: 'pointer' }}>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <Statistic
                title="进行中任务"
                value={data?.running_loops ?? 0}
                suffix="项"
                styleValue={{ color: 'rgb(var(--arcoblue-6))', fontVariantNumeric: 'tabular-nums' }}
              />
            </Skeleton>
          </Card>
        </Col>
      </Row>

      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        <Col xs={24} lg={8}>
          <Card>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <div className="mb-2 flex items-baseline justify-between">
                <span className="text-sm text-[var(--color-text-2)]">提示词缓存命中率</span>
                <span className="text-xl font-semibold text-[var(--color-text-1)] tabular-nums">
                  {formatPercent(data?.avg_cache_hit_ratio)}
                </span>
              </div>
              <Progress percent={cachePercent} showText={false} status="normal" />
            </Skeleton>
          </Card>
        </Col>

        <Col xs={24} sm={12} lg={8}>
          <Card hoverable onClick={() => router.push('/tool-calls?review_decision=deny')} style={{ cursor: 'pointer' }}>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <Statistic
                title="工具审核拦截"
                value={data?.reviewed_denied_tools ?? 0}
                suffix="次"
                styleValue={{
                  color:
                    (data?.reviewed_denied_tools ?? 0) > 0
                      ? 'rgb(var(--orange-6))'
                      : 'var(--color-text-1)',
                  fontVariantNumeric: 'tabular-nums',
                }}
              />
            </Skeleton>
          </Card>
        </Col>

        <Col xs={24} sm={12} lg={8}>
          <Card hoverable onClick={() => router.push('/runs?status=force_stopped')} style={{ cursor: 'pointer' }}>
            <Skeleton loading={loading && !data} text={{ rows: 2 }} animation>
              <Statistic
                title="超步强停次数"
                value={data?.force_stopped_runs ?? 0}
                suffix="次"
                styleValue={{
                  color:
                    (data?.force_stopped_runs ?? 0) > 0
                      ? 'rgb(var(--red-6))'
                      : 'var(--color-text-1)',
                  fontVariantNumeric: 'tabular-nums',
                }}
              />
            </Skeleton>
          </Card>
        </Col>
      </Row>
        </>
      )}

      <Card title="快捷入口" style={{ marginTop: 16 }}>
        <Row gutter={[12, 12]}>
          {QUICK_ENTRIES.map((entry) => (
            <Col key={entry.href} xs={12} sm={8} md={6}>
              <Button
                long
                type="secondary"
                style={{
                  height: 44,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  padding: '0 14px',
                }}
                onClick={() => router.push(entry.href)}
              >
                <span className="inline-flex items-center gap-2">
                  {entry.icon}
                  <span>{entry.title}</span>
                </span>
                <IconRight style={{ fontSize: 12, color: 'var(--color-text-3)' }} />
              </Button>
            </Col>
          ))}
        </Row>
      </Card>
    </div>
  );
}

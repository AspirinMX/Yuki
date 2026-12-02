'use client';

import { Button, Collapse, Descriptions, Message } from '@arco-design/web-react';
import { IconCopy } from '@arco-design/web-react/icon';

export interface DiagnosticItem {
  label: string;
  value?: string | number | null;
}

interface DiagnosticSectionProps {
  title?: string;
  items?: DiagnosticItem[];
  rawData?: unknown;
  rawLabel?: string;
}

function formatRawBlock(rawData: unknown): string {
  if (typeof rawData === 'string') {
    const trimmed = rawData.trim();
    if (
      (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
      (trimmed.startsWith('[') && trimmed.endsWith(']'))
    ) {
      try {
        return JSON.stringify(JSON.parse(trimmed), null, 2);
      } catch {
        return rawData;
      }
    }
    return rawData;
  }
  try {
    return JSON.stringify(rawData, null, 2);
  } catch {
    return String(rawData);
  }
}

export function DiagnosticSection({
  title = '技术诊断信息',
  items = [],
  rawData,
  rawLabel = '原始附加数据',
}: DiagnosticSectionProps) {
  const visibleItems = items.filter(
    (item) => item.value !== undefined && item.value !== null && String(item.value).trim() !== '',
  );
  const hasRaw =
    rawData !== undefined &&
    rawData !== null &&
    (typeof rawData !== 'object' || Object.keys(rawData as Record<string, unknown>).length > 0) &&
    (typeof rawData !== 'string' || rawData.trim() !== '');

  if (visibleItems.length === 0 && !hasRaw) {
    return null;
  }

  const handleCopy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      Message.success('已复制');
    } catch {
      Message.error('复制失败');
    }
  };

  return (
    <Collapse bordered={false} style={{ marginTop: 16 }}>
      <Collapse.Item header={title} name="diagnostic">
        {visibleItems.length > 0 && (
          <Descriptions
            column={1}
            size="small"
            layout="inline-horizontal"
            data={visibleItems.map((item) => {
              const text = String(item.value);
              return {
                label: item.label,
                value: (
                  <span className="inline-flex items-center gap-2 font-mono text-xs break-all">
                    <span>{text}</span>
                    <Button
                      size="mini"
                      type="text"
                      icon={<IconCopy />}
                      onClick={() => handleCopy(text)}
                    />
                  </span>
                ),
              };
            })}
          />
        )}
        {hasRaw && (
          <div style={{ marginTop: visibleItems.length > 0 ? 12 : 0 }}>
            <div className="mb-1 flex items-center justify-between text-xs text-[var(--color-text-3)]">
              <span>{rawLabel}</span>
              <Button
                size="mini"
                type="text"
                icon={<IconCopy />}
                onClick={() => handleCopy(formatRawBlock(rawData))}
              >
                复制
              </Button>
            </div>
            <pre className="admin-mono-pre">{formatRawBlock(rawData)}</pre>
          </div>
        )}
      </Collapse.Item>
    </Collapse>
  );
}

import { Suspense } from 'react';
import { ToolCallsView } from '@/features/tool-calls/tool-calls-view';

export default function ToolCallsPage() {
  return (
    <Suspense fallback={null}>
      <ToolCallsView />
    </Suspense>
  );
}

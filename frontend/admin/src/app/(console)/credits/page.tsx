import { Suspense } from 'react';
import { CreditsView } from '@/features/credits/credits-view';

export default function CreditsPage() {
  return (
    <Suspense fallback={null}>
      <CreditsView />
    </Suspense>
  );
}

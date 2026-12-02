import { Tabs, usePathname, useRouter } from 'expo-router';
import {
  FloatingIslandDock,
  type MainTabKey,
} from '@/components/glass/floating-island-dock';
import { GlassStage } from '@/components/glass/glass-stage';
import { useChat } from '@/stores/chat-store';

export default function TabsLayout() {
  const { totalUnread } = useChat();
  const pathname = usePathname();
  const router = useRouter();

  const activeTab: MainTabKey = pathname.endsWith('/explore')
    ? 'explore'
    : pathname.endsWith('/profile')
      ? 'profile'
      : 'index';

  const handleSelect = (tab: MainTabKey) => {
    if (tab === 'index') {
      router.replace('/(tabs)');
    } else if (tab === 'explore') {
      router.replace('/(tabs)/explore');
    } else {
      router.replace('/(tabs)/profile');
    }
  };

  return (
    <GlassStage
      overlay={
        <FloatingIslandDock
          activeTab={activeTab}
          totalUnread={totalUnread}
          onSelect={handleSelect}
        />
      }
    >
      <Tabs
        screenOptions={{
          headerShown: false,
          tabBarStyle: { display: 'none' },
          sceneStyle: { backgroundColor: 'transparent' },
        }}
        tabBar={() => null}
      >
        <Tabs.Screen name="index" options={{ title: '消息' }} />
        <Tabs.Screen name="explore" options={{ title: '发现' }} />
        <Tabs.Screen name="profile" options={{ title: '我的' }} />
      </Tabs>
    </GlassStage>
  );
}

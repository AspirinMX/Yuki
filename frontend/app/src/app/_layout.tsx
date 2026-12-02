import { Stack, useRouter, useSegments } from 'expo-router';
import * as SplashScreen from 'expo-splash-screen';
import { useEffect } from 'react';
import { StyleSheet } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { ModalPortalProvider } from '@/components/glass/modal-portal';
import { ImeProvider } from '@/components/ui/ime-provider';
import { AuthProvider, useAuth } from '@/stores/auth-store';
import { ChatProvider } from '@/stores/chat-store';
import { AppThemeProvider, useAppTheme } from '@/theme/theme-provider';

SplashScreen.preventAutoHideAsync().catch(() => undefined);

function RootNavigator() {
  const { ready, user } = useAuth();
  const { palette } = useAppTheme();
  const segments = useSegments();
  const router = useRouter();

  useEffect(() => {
    if (ready) {
      SplashScreen.hideAsync().catch(() => undefined);
    }
  }, [ready]);

  useEffect(() => {
    if (!ready) return;
    const inAuthGroup = segments[0] === '(auth)';
    if (!user && !inAuthGroup) {
      router.replace('/(auth)/login');
    } else if (user && inAuthGroup) {
      router.replace('/(tabs)');
    }
  }, [ready, user, segments, router]);

  return (
    <Stack
      screenOptions={{
        headerShown: false,
        contentStyle: { backgroundColor: palette.canvasBase },
        animation: 'ios_from_right',
      }}
    >
      <Stack.Screen name="(auth)" options={{ animation: 'fade' }} />
      <Stack.Screen name="(tabs)" options={{ animation: 'fade' }} />
      <Stack.Screen name="chat/[id]" />
      <Stack.Screen name="assistant/new" options={{ presentation: 'modal' }} />
      <Stack.Screen name="assistant/[id]/index" />
      <Stack.Screen name="assistant/[id]/edit" />
      <Stack.Screen name="assistant/[id]/schedules" />
      <Stack.Screen name="assistant/[id]/memory" />
      <Stack.Screen name="schedule/editor" options={{ presentation: 'modal' }} />
      <Stack.Screen name="mcp/index" />
    </Stack>
  );
}

export default function RootLayout() {
  return (
    <GestureHandlerRootView style={styles.root}>
      <SafeAreaProvider>
        <ImeProvider>
          <AppThemeProvider>
            <AuthProvider>
              <ChatProvider>
                <ModalPortalProvider>
                  <RootNavigator />
                </ModalPortalProvider>
              </ChatProvider>
            </AuthProvider>
          </AppThemeProvider>
        </ImeProvider>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}

const styles = StyleSheet.create({
  root: {
    flex: 1,
  },
});

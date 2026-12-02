import { LinearGradient } from 'expo-linear-gradient';
import { useRouter } from 'expo-router';
import { useState } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { GlassInput } from '@/components/ui/glass-input';
import { ApiError } from '@/lib/api/client';
import { useAuth } from '@/stores/auth-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

export default function LoginScreen() {
  const { palette } = useAppTheme();
  const { login } = useAuth();
  const router = useRouter();
  const insets = useSafeAreaInsets();

  const [identifier, setIdentifier] = useState('');
  const [password, setPassword] = useState('');
  const [errorMsg, setErrorMsg] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleLogin = async () => {
    const idTrim = identifier.trim();
    if (!idTrim || !password) {
      setErrorMsg('请输入账号和密码');
      return;
    }
    setErrorMsg('');
    setSubmitting(true);
    try {
      await login(idTrim, password);
      router.replace('/(tabs)');
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : '登录失败，请稍后重试');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <GlassStage>
      <KeyboardAvoidingView
        behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
        style={styles.flex}
      >
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={[
            styles.scrollContent,
            { paddingTop: insets.top + 48, paddingBottom: insets.bottom + 32 },
          ]}
        >
          <View style={styles.brandBlock}>
            <LinearGradient
              colors={[palette.accentGradient[0], palette.accentGradient[1]]}
              style={styles.logoMark}
            >
              <Text style={styles.logoLetter}>D</Text>
            </LinearGradient>
            <Text style={[styles.title, { color: palette.text }]}>Dot</Text>
          </View>

          <LiquidGlassSurface
            variant="bento"
            radius={28}
            contentStyle={styles.cardBody}
            style={styles.cardWrap}
          >
            <GlassInput
              label="账号"
              icon="mail"
              placeholder="用户名或邮箱"
              autoCapitalize="none"
              autoCorrect={false}
              value={identifier}
              onChangeText={setIdentifier}
            />

            <GlassInput
              label="密码"
              icon="lock"
              placeholder="请输入密码"
              secureTextEntry
              value={password}
              onChangeText={setPassword}
              onSubmitEditing={() => void handleLogin()}
            />

            {errorMsg ? (
              <Text style={[styles.errorText, { color: palette.danger }]}>{errorMsg}</Text>
            ) : null}

            <JellyPressable
              onPress={() => void handleLogin()}
              disabled={submitting}
              haptic="medium"
              style={styles.submitWrap}
            >
              <LinearGradient
                colors={[palette.accentGradient[0], palette.accentGradient[1]]}
                start={{ x: 0, y: 0 }}
                end={{ x: 1, y: 0 }}
                style={styles.submitBtn}
              >
                <Text style={styles.submitText}>{submitting ? '登录中…' : '登录'}</Text>
              </LinearGradient>
            </JellyPressable>
          </LiquidGlassSurface>

          <JellyPressable
            onPress={() => router.replace('/(auth)/register')}
            style={styles.switchBtn}
          >
            <Text style={[styles.switchText, { color: palette.textSecondary }]}>
              还没有账号？{' '}
              <Text style={{ color: palette.accent, fontWeight: '600' }}>使用邀请码注册</Text>
            </Text>
          </JellyPressable>
        </ScrollView>
      </KeyboardAvoidingView>
    </GlassStage>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  scrollContent: {
    flexGrow: 1,
    justifyContent: 'center',
    paddingHorizontal: 20,
  },
  brandBlock: {
    alignItems: 'center',
    marginBottom: 32,
    gap: 12,
  },
  logoMark: {
    width: 68,
    height: 68,
    borderRadius: 22,
    alignItems: 'center',
    justifyContent: 'center',
  },
  logoLetter: {
    color: '#FFFFFF',
    fontSize: 32,
    fontWeight: '800',
  },
  title: {
    fontSize: 30,
    fontWeight: '700',
    letterSpacing: -0.5,
  },
  cardWrap: {
    width: '100%',
    maxWidth: 420,
    alignSelf: 'center',
  },
  cardBody: {
    padding: 22,
    gap: 16,
  },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  submitWrap: {
    marginTop: 6,
  },
  submitBtn: {
    height: 50,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  submitText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '700',
  },
  switchBtn: {
    marginTop: 22,
    alignSelf: 'center',
    padding: 8,
  },
  switchText: {
    fontSize: 14,
  },
});

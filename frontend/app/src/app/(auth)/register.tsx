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
import { BentoCard } from '@/components/glass/bento-card';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { GroupedInputRow } from '@/components/ui/glass-input';
import { ApiError } from '@/lib/api/client';
import { useAuth } from '@/stores/auth-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

export default function RegisterScreen() {
  const { palette } = useAppTheme();
  const { register } = useAuth();
  const router = useRouter();
  const insets = useSafeAreaInsets();

  const [inviteCode, setInviteCode] = useState('');
  const [email, setEmail] = useState('');
  const [username, setUsername] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [password, setPassword] = useState('');
  const [errorMsg, setErrorMsg] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleRegister = async () => {
    if (!inviteCode.trim() || !email.trim() || !username.trim() || !password) {
      setErrorMsg('请完整填写必填项');
      return;
    }
    setErrorMsg('');
    setSubmitting(true);
    try {
      await register({
        invite_code: inviteCode.trim(),
        email: email.trim(),
        username: username.trim(),
        display_name: displayName.trim() || undefined,
        password,
      });
      router.replace('/(tabs)');
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : '注册失败，请稍后重试');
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
            { paddingTop: insets.top + 32, paddingBottom: insets.bottom + 32 },
          ]}
        >
          <View style={styles.headerBlock}>
            <Text style={[styles.title, { color: palette.text }]}>创建 Dot 账号</Text>
          </View>

          <View style={styles.formContainer}>
            <BentoCard padding={0} radius={Radii.card}>
              <GroupedInputRow
                label="邀请码"
                icon="key"
                placeholder="输入邀请码"
                autoCapitalize="characters"
                autoCorrect={false}
                value={inviteCode}
                onChangeText={setInviteCode}
              />

              <GroupedInputRow
                label="邮箱"
                icon="mail"
                placeholder="name@example.com"
                keyboardType="email-address"
                autoCapitalize="none"
                autoCorrect={false}
                value={email}
                onChangeText={setEmail}
              />

              <GroupedInputRow
                label="用户名"
                icon="person"
                placeholder="2 至 64 位字母或数字"
                autoCapitalize="none"
                autoCorrect={false}
                value={username}
                onChangeText={setUsername}
              />

              <GroupedInputRow
                label="昵称"
                icon="sparkles"
                placeholder="选填，默认使用用户名"
                value={displayName}
                onChangeText={setDisplayName}
              />

              <GroupedInputRow
                label="密码"
                icon="lock"
                placeholder="至少 6 位"
                secureTextEntry
                value={password}
                onChangeText={setPassword}
                onSubmitEditing={() => void handleRegister()}
                isLast
              />
            </BentoCard>

            {errorMsg ? (
              <Text style={[styles.errorText, { color: palette.danger }]}>{errorMsg}</Text>
            ) : null}

            <JellyPressable
              onPress={() => void handleRegister()}
              disabled={submitting}
              haptic="medium"
            >
              <View style={[styles.submitBtn, { backgroundColor: palette.accent }]}>
                <Text style={styles.submitText}>{submitting ? '注册中…' : '加入 Dot'}</Text>
              </View>
            </JellyPressable>
          </View>

          <JellyPressable
            onPress={() => router.replace('/(auth)/login')}
            style={styles.switchBtn}
          >
            <Text style={[styles.switchText, { color: palette.textSecondary }]}>
              已有账号？{' '}
              <Text style={{ color: palette.accent, fontWeight: '600' }}>返回登录</Text>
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
  headerBlock: {
    alignItems: 'center',
    marginBottom: 24,
  },
  title: {
    fontSize: 26,
    fontWeight: '700',
    letterSpacing: -0.4,
  },
  formContainer: {
    width: '100%',
    maxWidth: 420,
    alignSelf: 'center',
    gap: 16,
  },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  submitBtn: {
    height: 50,
    borderRadius: Radii.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  submitText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '600',
  },
  switchBtn: {
    marginTop: 20,
    alignSelf: 'center',
    padding: 8,
  },
  switchText: {
    fontSize: 14,
  },
});

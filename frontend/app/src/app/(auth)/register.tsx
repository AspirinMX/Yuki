import { useRouter } from 'expo-router';
import { useState } from 'react';
import { ScrollView, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppText as Text } from '@/components/ui/app-text';
import { GroupedInputRow } from '@/components/ui/glass-input';
import { ImeAwareView } from '@/components/ui/ime-provider';
import { ApiError } from '@/lib/api/client';
import { useAuth } from '@/stores/auth-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';
import { useAppTranslation } from '@/lib/i18n/provider';

export default function RegisterScreen() {
  const { t } = useAppTranslation();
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
      setErrorMsg(t('auth.registrationMissing'));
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
      router.replace('/(auth)/onboarding');
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : t('auth.registrationFailed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <GlassStage>
      <ImeAwareView style={styles.flex}>
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={[
            styles.scrollContent,
            { paddingTop: insets.top + 32, paddingBottom: insets.bottom + 32 },
          ]}
        >
          <View style={styles.headerBlock}>
            <Text style={[styles.title, { color: palette.text }]}>{t('auth.createAccount')}</Text>
          </View>

          <View style={styles.formContainer}>
            <BentoCard padding={0} radius={Radii.card}>
              <GroupedInputRow
                label={t('auth.inviteCode')}
                icon="key"
                placeholder={t('auth.enterInviteCode')}
                autoCapitalize="characters"
                autoCorrect={false}
                value={inviteCode}
                onChangeText={setInviteCode}
              />

              <GroupedInputRow
                label={t('auth.email')}
                icon="mail"
                placeholder="name@example.com"
                keyboardType="email-address"
                autoCapitalize="none"
                autoCorrect={false}
                value={email}
                onChangeText={setEmail}
              />

              <GroupedInputRow
                label={t('auth.username')}
                icon="person"
                placeholder={t('auth.usernameHint')}
                autoCapitalize="none"
                autoCorrect={false}
                value={username}
                onChangeText={setUsername}
              />

              <GroupedInputRow
                label={t('auth.nickname')}
                icon="sparkles"
                placeholder={t('auth.nicknameHint')}
                value={displayName}
                onChangeText={setDisplayName}
              />

              <GroupedInputRow
                label={t('auth.password')}
                icon="lock"
                placeholder={t('auth.passwordHint')}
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
                <Text style={styles.submitText}>{submitting ? t('auth.signingUp') : t('auth.join')}</Text>
              </View>
            </JellyPressable>
          </View>

          <JellyPressable
            onPress={() => router.replace('/(auth)/login')}
            style={styles.switchBtn}
          >
            <Text style={[styles.switchText, { color: palette.textSecondary }]}>
              {t('auth.hasAccount')}{' '}
              <Text style={{ color: palette.accent, fontWeight: '600' }}>{t('auth.backToLogin')}</Text>
            </Text>
          </JellyPressable>
        </ScrollView>
      </ImeAwareView>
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

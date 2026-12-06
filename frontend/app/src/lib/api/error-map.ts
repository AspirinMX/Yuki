import { translate as t } from '@/lib/i18n';

export interface BackendErrorBody {
  code?: string;
  error?: string;
}

export function translateClientError(status: number, body?: BackendErrorBody | null): string {
  const raw = (body?.error ?? '').toLowerCase();

  if (body?.code === 'invite_invalid' || raw.includes('invite')) {
    return t('error.invite');
  }
  if (raw.includes('suspended')) {
    return t('error.accountUnavailable');
  }
  if (raw.includes('password must be at least')) {
    return t('error.passwordLength');
  }
  if (raw.includes('valid email')) {
    return t('error.email');
  }
  if (raw.includes('username must be')) {
    return t('error.usernameLength');
  }
  if (raw.includes('duplicate') || raw.includes('already exists') || raw.includes('unique')) {
    return t('error.accountExists');
  }
  if (raw.includes('future run_at')) {
    return t('error.reminderPast');
  }
  if (raw.includes('name and endpoint')) {
    return t('error.nameAndServer');
  }

  if (status === 401) return t('error.unauthorized');
  if (status === 403) return t('error.forbidden');
  if (status === 404) return t('error.notFound');
  if (status === 409) return t('error.conflict');
  if (status >= 500) return t('error.serverBusy');

  return t('error.requestFailed');
}

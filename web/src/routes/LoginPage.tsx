import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router';
import { ariaInvalid } from '../a11y/aria';
import { forgetSessionEnd, safeReturnPath } from '../api/sessionExpiry';
import {
  authulaPostHeaders,
  booleanField,
  defaultAuthulaConfig,
  readAuthConfig,
  readJSON,
  type AuthConfig,
} from '../auth/authConfig';
import { BootstrapPanel } from '../auth/BootstrapPanel';
import { PasswordResetPanel } from '../auth/PasswordResetPanel';
import { LanguageSwitcher } from '../i18n/LanguageSwitcher';
import { ThemeSwitcher } from '../theme/ThemeSwitcher';
import { BrandMark } from '@/components/BrandMark';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { SecretInput } from '@/components/ui/secret-input';

type SubmitState = 'idle' | 'submitting';
type AuthulaStep = 'credentials' | 'totp';
type SubmitOutcome = 'done' | 'continue' | 'failed';
type LoginErrorKey =
  | 'login.errors.wrongCredentials'
  | 'login.errors.wrongCode'
  | 'login.errors.network'
  | 'login.errors.unavailable'
  | 'login.errors.tooMany';

interface ParticlePoint {
  id: string;
  x: number;
  y: number;
  r: number;
  delay: string;
}

interface ParticleLink {
  key: string;
  from: ParticlePoint;
  to: ParticlePoint;
  delay: string;
}

const unreadAuthConfig: AuthConfig = { authula: null, bootstrapAvailable: false };

const loginParticles = [
  { id: 'north-west', x: 8, y: 24, r: 0.58, delay: '-1s' },
  { id: 'west-low', x: 16, y: 68, r: 0.48, delay: '-4s' },
  { id: 'west-mid', x: 27, y: 38, r: 0.42, delay: '-2s' },
  { id: 'south-mid', x: 38, y: 78, r: 0.56, delay: '-6s' },
  { id: 'north-core', x: 47, y: 18, r: 0.5, delay: '-3s' },
  { id: 'center-core', x: 59, y: 52, r: 0.68, delay: '-5s' },
  { id: 'north-east', x: 70, y: 28, r: 0.44, delay: '-7s' },
  { id: 'south-east', x: 79, y: 72, r: 0.54, delay: '-2.5s' },
  { id: 'east-mid', x: 90, y: 42, r: 0.46, delay: '-4.5s' },
  { id: 'far-south-east', x: 96, y: 84, r: 0.62, delay: '-8s' },
] as const satisfies readonly ParticlePoint[];

const loginLinks: readonly ParticleLink[] = [
  { key: 'north-west-west-mid', from: loginParticles[0], to: loginParticles[2], delay: '0s' },
  { key: 'west-low-west-mid', from: loginParticles[1], to: loginParticles[2], delay: '-0.7s' },
  { key: 'west-low-south-mid', from: loginParticles[1], to: loginParticles[3], delay: '-1.4s' },
  { key: 'west-mid-north-core', from: loginParticles[2], to: loginParticles[4], delay: '-2.1s' },
  { key: 'west-mid-center-core', from: loginParticles[2], to: loginParticles[5], delay: '-2.8s' },
  { key: 'south-mid-center-core', from: loginParticles[3], to: loginParticles[5], delay: '-3.5s' },
  { key: 'north-core-north-east', from: loginParticles[4], to: loginParticles[6], delay: '-4.2s' },
  { key: 'center-core-north-east', from: loginParticles[5], to: loginParticles[6], delay: '-4.9s' },
  { key: 'center-core-south-east', from: loginParticles[5], to: loginParticles[7], delay: '-5.6s' },
  { key: 'north-east-east-mid', from: loginParticles[6], to: loginParticles[8], delay: '-6.3s' },
  { key: 'south-east-east-mid', from: loginParticles[7], to: loginParticles[8], delay: '-7s' },
  {
    key: 'south-east-far-south-east',
    from: loginParticles[7],
    to: loginParticles[9],
    delay: '-7.7s',
  },
];

function percent(value: number): string {
  return `${String(value)}%`;
}

// The sign-in is still tried on Authula's defaults when the config read fails.
function authulaHeaders(config: AuthConfig): Record<string, string> {
  const headers = authulaPostHeaders(config.authula ?? defaultAuthulaConfig);
  if (headers === null) {
    throw new Error('missing csrf token');
  }
  return headers;
}

function authulaPath(config: AuthConfig, path: string): string {
  return `${(config.authula ?? defaultAuthulaConfig).basePath}${path}`;
}

// 422 is a request Authula could not read as an address and a password. Every other refusal
// (CSRF, a lockout, a failure of Aura's own) says nothing about them.
function signInErrorOf(status: number): LoginErrorKey {
  if (status === 401 || status === 422) return 'login.errors.wrongCredentials';
  if (status === 429) return 'login.errors.tooMany';
  return 'login.errors.unavailable';
}

type SignInNotice = 'login.passwordChanged' | 'login.sessionExpired';

// A password change ended the session on purpose, so its notice wins over "expired".
function signInNoticeOf(searchParams: URLSearchParams): SignInNotice | null {
  if (searchParams.get('password_changed') === '1') return 'login.passwordChanged';
  if (searchParams.get('expired') === '1') return 'login.sessionExpired';
  return null;
}

export function LoginPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();
  const { t } = useTranslation();
  const notice = signInNoticeOf(searchParams);
  const returnPath = safeReturnPath(searchParams.get('next'));

  const [state, setState] = useState<SubmitState>('idle');
  const [authConfig, setAuthConfig] = useState<AuthConfig>(unreadAuthConfig);
  const [authulaStep, setAuthulaStep] = useState<AuthulaStep>('credentials');
  const [useBackupCode, setUseBackupCode] = useState(false);
  const [error, setError] = useState<LoginErrorKey | null>(null);
  const [resetOpen, setResetOpen] = useState(false);
  const [bootstrapOpen, setBootstrapOpen] = useState(false);
  const [bootstrapCreated, setBootstrapCreated] = useState(false);
  const emailRef = useRef<HTMLInputElement>(null);
  const codeRef = useRef<HTMLInputElement>(null);
  const configRead = useRef<Promise<AuthConfig>>(null);

  useEffect(() => {
    let cancelled = false;
    configRead.current = readAuthConfig();
    void configRead.current.then((config) => {
      if (!cancelled) {
        setAuthConfig(config);
        if (config.bootstrapAvailable) {
          setBootstrapOpen(true);
        }
      }
    });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (authulaStep === 'totp') {
      codeRef.current?.focus();
    }
  }, [authulaStep]);

  async function submitAuthulaCredentials(form: HTMLFormElement): Promise<SubmitOutcome> {
    const data = new FormData(form);
    const email = data.get('email');
    const password = data.get('password');
    return signInAuthula(
      typeof email === 'string' ? email : '',
      typeof password === 'string' ? password : '',
      returnPath,
    );
  }

  // The config carries the CSRF token: a submit that beats its answer waits for it, and one
  // that finds the read failed (Aura restarting) reads it again.
  async function signInConfig(): Promise<AuthConfig> {
    const read = await configRead.current;
    if (read !== null && read.authula !== null) return read;
    configRead.current = readAuthConfig();
    const retried = await configRead.current;
    setAuthConfig(retried);
    return retried;
  }

  // Authula refuses a dead CSRF token with 403 before it looks at what was sent, so the same
  // request goes once more with a new one and counts as no second guess.
  async function postAuthula(path: string, body: unknown) {
    async function send() {
      const config = await signInConfig();
      return fetch(authulaPath(config, path), {
        method: 'POST',
        headers: authulaHeaders(config),
        body: JSON.stringify(body),
        credentials: 'same-origin',
      });
    }
    const res = await send();
    if (res.status !== 403) return res;
    configRead.current = null;
    return send();
  }

  async function signInAuthula(
    email: string,
    password: string,
    donePath: string,
  ): Promise<SubmitOutcome> {
    const res = await postAuthula('/email-password/sign-in', { email, password });
    if (!res.ok) {
      setError(signInErrorOf(res.status));
      return 'failed';
    }
    const payload = await readJSON(res);
    if (booleanField(payload, 'totp_redirect')) {
      setAuthulaStep('totp');
      return 'continue';
    }
    enterCockpit(donePath);
    return 'done';
  }

  // Sign-out stays inside this SPA, so the cache still holds the previous identity's `me`
  // (fresh for 60 s) and lists, and the reason a password change set for its end; a new session
  // must not inherit either.
  function enterCockpit(path: string) {
    queryClient.clear();
    forgetSessionEnd();
    // The mail client is Gofer's own pages behind Caddy, not a route of this SPA. Either way
    // the login page leaves the history, or Back would show it to a signed-in person.
    if (path.startsWith('/MailClient/')) {
      window.location.replace(path);
      return;
    }
    void navigate(path, { replace: true });
  }

  async function submitAuthulaCode(form: HTMLFormElement): Promise<SubmitOutcome> {
    const data = new FormData(form);
    const code = data.get('code');
    const trustDevice = data.get('trust_device') === 'on';
    const path = useBackupCode ? '/totp/verify-backup-code' : '/totp/verify';
    const res = await postAuthula(path, {
      code: typeof code === 'string' ? code : '',
      trust_device: trustDevice,
    });
    if (res.ok) {
      enterCockpit(returnPath);
      return 'done';
    }
    setError('login.errors.wrongCode');
    return 'failed';
  }

  function focusActiveField() {
    if (authulaStep === 'totp') {
      codeRef.current?.focus();
      return;
    }
    emailRef.current?.focus();
  }

  async function submit(form: HTMLFormElement) {
    setError(null);
    setState('submitting');

    let outcome: SubmitOutcome = 'failed';
    try {
      outcome =
        authulaStep === 'totp'
          ? await submitAuthulaCode(form)
          : await submitAuthulaCredentials(form);
    } catch {
      setError('login.errors.network');
    } finally {
      setState('idle');
      if (outcome === 'failed') {
        focusActiveField();
      }
    }
  }

  async function signInAfterBootstrap(created: {
    readonly email: string;
    readonly password: string;
  }) {
    setError(null);
    try {
      const outcome = await signInAuthula(created.email, created.password, '/?onboarding=1');
      if (outcome === 'continue') {
        setBootstrapOpen(false);
      }
    } catch {
      setError('login.errors.network');
    }
  }

  const submitting = state === 'submitting';
  const credentialError = error === 'login.errors.wrongCredentials';
  const codeError = error !== null && authulaStep === 'totp';
  const showBootstrapPanel = bootstrapOpen && (authConfig.bootstrapAvailable || bootstrapCreated);
  const submitLabel =
    authulaStep === 'totp'
      ? submitting
        ? t('login.authula.verifyInFlight')
        : t('login.authula.verifyCta')
      : submitting
        ? t('login.ctaInFlight')
        : t('login.cta');

  return (
    <main className="relative isolate grid min-h-dvh place-items-center overflow-hidden bg-bg px-6 py-8 text-text">
      <LoginParticleBackground />
      <Card className="relative z-10 w-full max-w-md gap-0 rounded-[var(--radius-xl)] bg-surface/95 p-5 shadow-[0_28px_90px_rgb(0_0_0_/_0.34)] backdrop-blur-xl sm:p-6">
        <div className="flex items-center justify-between gap-2 pb-5">
          <ThemeSwitcher />
          <LanguageSwitcher />
        </div>
        <div className="flex flex-col items-center gap-3 pb-6">
          <BrandMark size={112} label="Aura" className="h-24 w-24 text-text sm:h-28 sm:w-28" />
          <h1 className="font-display text-3xl font-medium text-text">{t('login.title')}</h1>
          <p className="text-sm text-text-muted">{t('login.subtitle')}</p>
        </div>

        {notice === null ? null : (
          <Alert role="status" className="mb-3">
            <AlertDescription>{t(notice)}</AlertDescription>
          </Alert>
        )}

        {resetOpen ? (
          <PasswordResetPanel
            onCancel={() => {
              setResetOpen(false);
              setError(null);
            }}
          />
        ) : showBootstrapPanel ? (
          <BootstrapPanel
            onCancel={() => {
              setBootstrapOpen(false);
              setBootstrapCreated(false);
              setError(null);
            }}
            onCreated={(created) => {
              setBootstrapCreated(true);
              setAuthConfig((config) => ({ ...config, bootstrapAvailable: false }));
              void signInAfterBootstrap(created);
            }}
          />
        ) : (
          <form
            aria-busy={submitting}
            aria-label={t('login.cta')}
            onSubmit={(event) => {
              event.preventDefault();
              void submit(event.currentTarget);
            }}
            className="flex flex-col gap-3"
            noValidate
          >
            {authulaStep === 'credentials' ? (
              <>
                <div className="flex flex-col gap-1">
                  <Label htmlFor="authula-email">{t('login.authula.emailLabel')}</Label>
                  <Input
                    key="authula-email"
                    ref={emailRef}
                    id="authula-email"
                    name="email"
                    type="email"
                    autoComplete="username"
                    aria-invalid={ariaInvalid(credentialError)}
                    className="min-h-[var(--row-h)] bg-surface-2 text-sm"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <Label htmlFor="authula-password">{t('login.authula.passwordLabel')}</Label>
                  <SecretInput
                    id="authula-password"
                    name="password"
                    autoComplete="current-password"
                    aria-invalid={ariaInvalid(credentialError)}
                    showLabel={t('login.authula.showPassword')}
                    hideLabel={t('login.authula.hidePassword')}
                    className="min-h-[var(--row-h)] bg-surface-2 text-sm"
                  />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  {authConfig.bootstrapAvailable ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setBootstrapCreated(false);
                        setBootstrapOpen(true);
                        setError(null);
                      }}
                      className="px-0 text-sm text-accent-text hover:bg-transparent hover:text-accent-text hover:underline"
                    >
                      {t('login.bootstrap.openCta')}
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setResetOpen(true);
                      setError(null);
                    }}
                    className="px-0 text-sm text-accent-text hover:bg-transparent hover:text-accent-text hover:underline"
                  >
                    {t('login.authula.forgotPassword')}
                  </Button>
                </div>
              </>
            ) : (
              <>
                <div className="flex flex-col gap-1">
                  <Label htmlFor="authula-code">
                    {useBackupCode
                      ? t('login.authula.backupCodeLabel')
                      : t('login.authula.totpLabel')}
                  </Label>
                  <Input
                    key={useBackupCode ? 'authula-backup-code' : 'authula-totp-code'}
                    ref={codeRef}
                    id="authula-code"
                    name="code"
                    type="text"
                    inputMode={useBackupCode ? 'text' : 'numeric'}
                    autoComplete="one-time-code"
                    aria-invalid={ariaInvalid(codeError)}
                    className="min-h-[var(--row-h)] bg-surface-2 text-sm"
                  />
                </div>
                <Label className="flex items-center gap-2 text-sm font-normal text-text-muted">
                  <Checkbox name="trust_device" />
                  {t('login.authula.trustDevice')}
                </Label>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setUseBackupCode((value) => !value);
                    setError(null);
                  }}
                  className="self-start px-0 text-sm text-accent-text hover:bg-transparent hover:text-accent-text hover:underline"
                >
                  {useBackupCode
                    ? t('login.authula.useTotpCode')
                    : t('login.authula.useBackupCode')}
                </Button>
              </>
            )}

            {error !== null ? (
              <Alert variant="destructive">
                <AlertDescription>{t(error)}</AlertDescription>
              </Alert>
            ) : null}

            <Button type="submit" disabled={submitting} className="text-sm">
              {submitLabel}
            </Button>
          </form>
        )}
      </Card>
    </main>
  );
}

function LoginParticleBackground() {
  return (
    <div
      aria-hidden="true"
      data-login-background=""
      data-testid="login-animated-background"
      className="pointer-events-none absolute inset-0 -z-10 overflow-hidden"
    >
      <div className="login-animated-field absolute inset-0" />
      <svg
        className="login-particle-network absolute inset-0 h-full w-full"
        viewBox="0 0 100 100"
        preserveAspectRatio="xMidYMid slice"
        focusable="false"
      >
        <g className="login-network-layer">
          {loginLinks.map((link) => (
            <line
              key={link.key}
              data-login-link=""
              x1={link.from.x}
              y1={link.from.y}
              x2={link.to.x}
              y2={link.to.y}
              style={{ animationDelay: link.delay }}
            />
          ))}
          {loginParticles.map((particle) => (
            <circle
              key={particle.id}
              data-login-particle=""
              cx={particle.x}
              cy={particle.y}
              r={particle.r}
              style={{
                animationDelay: particle.delay,
                transformOrigin: `${percent(particle.x)} ${percent(particle.y)}`,
              }}
            />
          ))}
          <path
            className="login-signal-path"
            d="M8 24 L27 38 L59 52 L70 28 L90 42 L96 84"
            vectorEffect="non-scaling-stroke"
          />
        </g>
      </svg>
    </div>
  );
}

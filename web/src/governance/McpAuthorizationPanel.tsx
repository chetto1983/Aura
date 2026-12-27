import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  MCP_FLOW_MAX_POLL_FAILURES,
  MCP_FLOW_POLL_MS,
  pasteMcpAuthorization,
  pollMcpAuthorizationFlow,
  revokeMcpAuthorization,
  startMcpAuthorization,
} from './mcpAuthApi';
import { useConnectorAccount, useLookAgainOn } from './connectors/useConnectors';
import { SignInImageGate } from './SignInImageGate';
import { HttpError } from '@/api/json';
import { CardAlert, CardBlock, PressRow, SettingsCard, TextRow } from '@/settings/SettingsRows';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { PHONE_FIELD_TEXT } from '@/settings/fieldClasses';

// "Il tuo account": a connector that authorizes a person rather than the deployment.
//
// The affordances follow LibreChat's McpOAuthDialog: once a consent URL exists the human gets
// more than one way to reach it (continue in this browser, or copy the link and finish somewhere
// else), because the cockpit is often open on a machine that is not the one holding the password
// manager, and because a popup blocker can swallow the tab.
//
// The waiting half is Hermes's dashboard loop (start, then poll until approved or error,
// absorbing a few consecutive failures rather than reading one dropped request as an abandoned
// authorization). Here that loop is react-query's refetchInterval + retry.

export interface McpAuthorizationPanelProps {
  readonly serverName: string;
  /** The connector does not work without the account. One that answered without it shows no
   * part, unless it holds a grant, held one, or a consent is under way. */
  readonly needed?: boolean;
  /** The connector's state says it wants the account now: a grant held is no longer accepted. */
  readonly refused?: boolean;
  /** Where to offer the connection when the connector works without it and there is no "Il tuo
   * account" to show: a place in the technical details. */
  readonly offerIn?: HTMLElement | null;
  /** The server's own words for what went wrong, for the technical details. */
  readonly onProblem?: (reason: string) => void;
}

const COPY = 'governance.mcp.account.';

/** The sentence the server sent, when it sent one. */
function reasonOf(error: unknown): string {
  if (error instanceof HttpError && error.reason !== '') return error.reason;
  return error instanceof Error ? error.message : '';
}

export function McpAuthorizationPanel({
  serverName,
  needed = true,
  refused = false,
  offerIn = null,
  onProblem,
}: McpAuthorizationPanelProps) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [flowId, setFlowId] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [ownBrowser, setOwnBrowser] = useState(false);
  const [address, setAddress] = useState('');
  const [imageProblem, setImageProblem] = useState('');

  const authorization = useConnectorAccount(serverName);
  const known = authorization.data;
  useLookAgainOn(
    serverName,
    known === undefined ? undefined : `${String(known.authorized)} ${String(known.expired)}`,
  );

  const flow = useQuery({
    queryKey: ['mcp-authorization-flow', flowId],
    queryFn: () => pollMcpAuthorizationFlow(flowId ?? ''),
    enabled: flowId !== null,
    // Polling stops the moment the flow resolves either way. A spinner that never ends
    // is worse than an error: it never tells anyone what to do next.
    refetchInterval: (query) =>
      query.state.status !== 'error' && query.state.data?.status === 'authorization_required'
        ? MCP_FLOW_POLL_MS
        : false,
    retry: (count, error) =>
      !(error instanceof HttpError && error.status === 404) && count < MCP_FLOW_MAX_POLL_FAILURES,
  });

  // A change of authorization changes what the probe finds, and the page's tool count and last
  // error are all that probe. Re-reading only the stored state left a just-authorized server
  // showing the failure from before consent until a reload (measured 2026-09-23: Linear mounted
  // with 68 tools, card said 0 and "dial failed").
  const refreshAuthorizationViews = useCallback(
    () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: ['mcp-authorization', serverName] }),
        queryClient.invalidateQueries({ queryKey: ['governance', 'mcp', 'probe', serverName] }),
      ]),
    [queryClient, serverName],
  );

  const paste = useMutation({
    mutationFn: (returnAddress: string) => pasteMcpAuthorization(flowId ?? '', returnAddress),
    onSuccess: (completed) => {
      queryClient.setQueryData(['mcp-authorization-flow', completed.flowId], completed);
      setAddress('');
    },
  });

  const start = useMutation({
    mutationFn: (via: 'paste' | undefined) => startMcpAuthorization(serverName, via),
    onSuccess: (started, via) => {
      setOwnBrowser(via === 'paste' || (!started.preparing && started.via === 'paste'));
      setAddress('');
      paste.reset();
      setFlowId(started.preparing ? null : started.flowId);
      if (!started.preparing) {
        const destination = started.signInUrl ?? started.authorizationUrl;
        if (destination) window.open(destination, '_blank', 'noopener,noreferrer');
      }
    },
  });

  const revoke = useMutation({
    mutationFn: () => revokeMcpAuthorization(serverName),
    onSuccess: async () => {
      // Both halves of the tracked flow go: the start response still carries the consent URL
      // it was handed, and `live` falls back to it once the poll is gone.
      setFlowId(null);
      start.reset();
      await refreshAuthorizationViews();
    },
  });

  const started = start.data?.preparing ? undefined : start.data;
  const live = flow.data ?? started;
  const preparing = start.data?.preparing === true;
  const waitingURL =
    !flow.isError && live?.status === 'authorization_required'
      ? ((started?.flowId === live.flowId ? started.signInUrl : undefined) ??
        live.authorizationUrl ??
        '')
      : '';
  const approved = live?.status === 'approved';
  const runStart = start.mutate;
  const startPrepared = useCallback(() => {
    runStart(undefined);
  }, [runStart]);
  const startPaste = useCallback(() => {
    runStart('paste');
  }, [runStart]);

  // The one thing the poll cannot express by itself: once the redirect has landed, the STORED
  // state is what the panel must render, so it has to be re-read.
  useEffect(() => {
    if (!approved) return;
    void refreshAuthorizationViews();
  }, [approved, refreshAuthorizationViews]);

  const failedError = paste.error ?? start.error ?? revoke.error;
  const failed = live?.status === 'error' || flow.isError || failedError !== null;
  // What the server said is in its own words: it goes to the technical details, not the page.
  const problem = [
    live?.error,
    started?.reason,
    reasonOf(failedError),
    preparing ? imageProblem : '',
  ]
    .filter((text) => text !== undefined && text !== '')
    .join(' · ');
  useEffect(() => {
    onProblem?.(problem);
  }, [onProblem, problem]);

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(waitingURL);
      setCopied(true);
      setTimeout(() => {
        setCopied(false);
      }, 2000);
    } catch {
      setCopied(false);
    }
  };

  // The offer goes as this part comes, far from it on the page, and would take the focus with it.
  const fromOffer = useRef(false);
  const bringHere = useCallback((part: HTMLElement | null) => {
    if (part === null || !fromOffer.current) return;
    fromOffer.current = false;
    part.focus();
    // jsdom, unlike a browser, has no scrollIntoView.
    if (typeof part.scrollIntoView === 'function') part.scrollIntoView({ block: 'nearest' });
  }, []);

  if (known === undefined) {
    // Only a connector that wants the account has something to lose by the read failing.
    if (!authorization.isError || !refused) return null;
    return (
      <SettingsCard title={t(`${COPY}title`)}>
        <CardAlert>{t(`${COPY}unreadable`)}</CardAlert>
        <PressRow
          label={t('governance.retry')}
          onPress={() => {
            void authorization.refetch();
          }}
        />
      </SettingsCard>
    );
  }
  if (!known.supported) return null;
  const connect = () => {
    start.mutate(undefined);
  };
  const connectFromOffer = () => {
    fromOffer.current = true;
    connect();
  };
  // A start that failed is under way too: what it says belongs to the account's part.
  const underWay = start.isPending || start.isError || start.data !== undefined || flowId !== null;
  if (!(needed || known.authorized || known.expired || underWay)) {
    return offerIn === null
      ? null
      : createPortal(<PressRow label={t(`${COPY}offer`)} onPress={connectFromOffer} />, offerIn);
  }

  const linked = known.authorized && !refused;
  const idle = !waitingURL && !preparing;
  const lost = known.expired ? 'expired' : known.authorized ? 'refused' : 'notLinked';
  const until = known.expiresAt ? new Date(known.expiresAt).toLocaleString(i18n.language) : '';

  return (
    <SettingsCard title={t(`${COPY}title`)} cardRef={bringHere}>
      {idle ? (
        <TextRow>
          {linked
            ? [t(`${COPY}linked`), until].filter((part) => part !== '').join(' · ')
            : t(`${COPY}${lost}`)}
        </TextRow>
      ) : null}

      {preparing ? (
        <CardBlock>
          <SignInImageGate
            onReady={startPrepared}
            onPaste={startPaste}
            onProblem={setImageProblem}
          />
        </CardBlock>
      ) : null}

      {waitingURL ? (
        <>
          <CardBlock>
            <p className="text-base text-text">{t(`${COPY}waiting`)}</p>
            {/* The URL is shown, not merely opened: a blocked popup would otherwise leave no way
                forward, and the cockpit is frequently not on the machine that can consent. */}
            <Input
              readOnly
              dir="ltr"
              value={waitingURL}
              aria-label={t(`${COPY}copyLink`)}
              onFocus={(event) => {
                event.currentTarget.select();
              }}
              className={`min-h-[44px] text-base text-text-muted ${PHONE_FIELD_TEXT}`}
            />
            {ownBrowser ? (
              <form
                className="flex flex-col gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  paste.mutate(address);
                }}
              >
                <p className="text-[0.9rem] text-text-muted">{t(`${COPY}pasteHint`)}</p>
                <label className="flex flex-col gap-1 text-[0.9rem] text-text-muted">
                  {t(`${COPY}returnAddress`)}
                  <Input
                    value={address}
                    onChange={(event) => {
                      setAddress(event.target.value);
                    }}
                    dir="ltr"
                    autoComplete="off"
                    spellCheck={false}
                    maxLength={16 * 1024}
                    className={`min-h-[44px] text-base ${PHONE_FIELD_TEXT}`}
                  />
                </label>
                <Button type="submit" disabled={paste.isPending || !address.trim()}>
                  {t(`${COPY}completeSignIn`)}
                </Button>
              </form>
            ) : null}
          </CardBlock>
          <PressRow
            label={t(`${COPY}openAgain`)}
            onPress={() => {
              window.open(waitingURL, '_blank', 'noopener,noreferrer');
            }}
          />
          <PressRow
            label={t(copied ? `${COPY}copied` : `${COPY}copyLink`)}
            onPress={() => {
              void copyLink();
            }}
          />
        </>
      ) : null}

      {idle ? (
        <>
          <PressRow
            label={t(
              start.isPending ? `${COPY}starting` : linked ? `${COPY}reconnect` : `${COPY}connect`,
            )}
            disabled={start.isPending}
            onPress={connect}
          />
          <PressRow
            label={t(`${COPY}ownBrowser`)}
            disabled={start.isPending}
            onPress={() => {
              start.mutate('paste');
            }}
          />
          {known.authorized ? (
            <PressRow
              label={t(`${COPY}disconnect`)}
              tone="danger"
              disabled={revoke.isPending}
              onPress={() => {
                revoke.mutate();
              }}
            />
          ) : null}
        </>
      ) : null}

      {failed ? <CardAlert>{t(flow.isError ? 'signIn.failed' : `${COPY}failed`)}</CardAlert> : null}
    </SettingsCard>
  );
}

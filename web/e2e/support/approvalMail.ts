import { CONV_ID } from './calmPrismFixture';

// Rows of GET /api/approvals as the server sends them for a call that waits (approvals_api.go).

const BODY = 'Buongiorno Anna,\nin allegato quanto richiesto.\n\nUn saluto';

export function gated(token: string, tool: string, args: string, over: Record<string, unknown>) {
  return {
    token,
    conversation_id: CONV_ID,
    kind: 'approval',
    question: `Approve ${tool}?`,
    recipients: 'anna.bianchi@example.test',
    options: ['once', 'session', 'always'].map((scope) => ({
      label: scope,
      value: `gateway_scope:${scope}:${tool}`,
    })),
    priority: 80,
    tool_call_id: token,
    presentation: { key: 'approval.gateway.mutation', params: { tool, risk: 'destructive', args } },
    ...over,
  };
}

export const mail = (token: string, subject: string, body: string = BODY) =>
  gated(
    token,
    'mail__send_message',
    `to: anna.bianchi@example.test\nsubject: ${subject}\nbody: ${body.replaceAll('\n', '\n  ')}`,
    { title: 'Send a message', message: { fields: ['subject', 'body'], subject } },
  );

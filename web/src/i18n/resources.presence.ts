// The chat presence's lines (`chat.presence.*`, spec 2026-12-17-aura-avatar-design.md), split
// out of resources.ts to keep that file under the 600-LOC cap. Aura speaks in the first person
// and addresses the operator with "tu". Add every key to BOTH en AND it: a missing key in
// either language fails the parity gate.

export const chatPresenceEn = {
  name: 'Aura',
  idle: 'Available',
  working: 'Working…',
  awaitingApproval: 'Waiting for your approval',
  needsInput: 'Waiting for your answer',
  queued: 'A task is queued',
  success: 'Done',
  error: 'Something went wrong',
};

export const chatPresenceIt = {
  name: 'Aura',
  idle: 'Disponibile',
  working: 'Sto lavorando…',
  awaitingApproval: 'Aspetto la tua approvazione',
  needsInput: 'Aspetto una tua risposta',
  queued: 'Un compito è in coda',
  success: 'Fatto',
  error: 'Qualcosa è andato storto',
};

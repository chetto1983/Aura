import type { TFunction } from 'i18next';
import type { SchedulerTask } from './governanceApi';
import { payloadText, payloadTitle } from './schedulerPayload';
import { kindLabel } from './scheduleWords';

// taskName is the name the agent or the operator gave the task; one without a name says its kind.
// A mail watch's text is its kind and the account it reads, so there the text is the fuller name.
export function taskName(task: Pick<SchedulerTask, 'Kind' | 'Payload'>, t: TFunction): string {
  const kind = kindLabel(task.Kind, t);
  const text = payloadText(task.Kind, task.Payload);
  return payloadTitle(task.Payload) || (text.startsWith(kind) ? text : kind);
}

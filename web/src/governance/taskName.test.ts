import { describe, expect, it } from 'vitest';
import i18n from '../i18n/i18n';
import { taskName } from './taskName';

describe('taskName', () => {
  const t = i18n.getFixedT('it');

  it('prefers the title the task was given', () => {
    expect(taskName({ Kind: 'reminder', Payload: { title: 'Pillola', text: 'x' } }, t)).toBe(
      'Pillola',
    );
  });

  it('says the kind for a task without a title', () => {
    expect(taskName({ Kind: 'reminder', Payload: { text: 'bere' } }, t)).toBe('Promemoria');
  });

  it('names the memory tidy and the mail alerts by their kind', () => {
    expect(taskName({ Kind: 'memory_tidy', Payload: {} }, t)).toBe('Riordino memoria');
    expect(taskName({ Kind: 'mail_alert', Payload: {} }, t)).toBe('Avvisi mail');
    const en = i18n.getFixedT('en');
    expect(taskName({ Kind: 'memory_tidy', Payload: {} }, en)).toBe('Memory tidy');
    expect(taskName({ Kind: 'mail_alert', Payload: {} }, en)).toBe('Mail alerts');
  });

  it('shows an unknown kind as the server wrote it', () => {
    expect(taskName({ Kind: 'something_new', Payload: undefined }, t)).toBe('something_new');
  });
});

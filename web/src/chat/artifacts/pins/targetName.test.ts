import { beforeEach, describe, expect, it } from 'vitest';
import i18n from '../../../i18n/i18n';
import { targetName } from './targetName';

describe('targetName', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('it');
  });

  it.each([
    [{ kind: 'element', tag: 'h2', text: 'Ordini' }, 'Titolo «Ordini»'],
    [{ kind: 'element', tag: 'button', text: 'Salva' }, 'Pulsante «Salva»'],
    [{ kind: 'element', tag: 'svg' }, 'Grafico'],
    [{ kind: 'element', tag: 'div', text: 'Resi 3' }, 'Riquadro «Resi 3»'],
    [{ kind: 'element', tag: 'constructor' }, 'Riquadro'],
    [{ kind: 'element' }, 'Riquadro'],
    [{ kind: 'area' }, 'Una zona'],
  ] as const)('names %j in words', (target, name) => {
    expect(targetName(target, i18n.t)).toBe(name);
  });
});

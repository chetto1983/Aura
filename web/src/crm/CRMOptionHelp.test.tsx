import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import type { CRMSchemaField } from './crmApi';
import { CRMOptionHelp } from './CRMOptionHelp';
import i18n from '@/i18n/i18n';

const STAGE: CRMSchemaField = {
  name: 'Fase',
  type: 'select',
  options: [
    { id: 'pro', label: 'Prospezione', description: 'Ricerca di un nuovo cliente.' },
    { id: 'qua', label: 'Qualificazione' },
    { id: 'neg', label: 'Negoziazione', description: 'Trattativa su prezzo e condizioni.' },
  ],
};

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

describe('CRMOptionHelp', () => {
  it('shows no help when no option has a description', () => {
    const plain: CRMSchemaField = {
      name: 'Origine',
      type: 'select',
      options: [
        { id: 'f', label: 'Fiera' },
        { id: 'w', label: 'Web' },
      ],
    };
    const { container } = render(<CRMOptionHelp code="source" field={plain} chosen="f" />);
    expect(container.innerHTML).toBe('');
  });

  it('lists every stage with its description, the chosen one marked', async () => {
    render(<CRMOptionHelp code="stage" field={STAGE} chosen="neg" />);
    fireEvent.click(screen.getByRole('button', { name: 'Spiegazione delle fasi' }));
    const help = await screen.findByRole('dialog');
    const terms = within(help).getAllByRole('term');
    expect(terms.map((term) => term.textContent)).toEqual([
      'Prospezione',
      'Qualificazione',
      'Negoziazione',
    ]);
    expect(
      within(help)
        .getAllByRole('definition')
        .map((d) => d.textContent),
    ).toEqual(['Ricerca di un nuovo cliente.', '—', 'Trattativa su prezzo e condizioni.']);
    expect(terms[2]?.closest('[aria-current="true"]')).not.toBeNull();
    expect(help.querySelectorAll('[aria-current="true"]')).toHaveLength(1);
  });

  it('names a field other than the stage by its own name', () => {
    render(<CRMOptionHelp code="priority" field={{ ...STAGE, name: 'Priorità' }} chosen="" />);
    expect(screen.getAllByRole('button', { name: 'Spiegazione di Priorità' })).toHaveLength(1);
  });

  // Enter on a native button is the browser's click, which jsdom does not synthesise: the lab VM
  // run opens it with Enter. Here, Escape closes it and focus goes back to the button.
  it('closes with Escape and gives focus back to the button', async () => {
    render(<CRMOptionHelp code="stage" field={STAGE} chosen="pro" />);
    const open = screen.getByRole('button', { name: 'Spiegazione delle fasi' });
    open.focus();
    fireEvent.click(open);
    const help = await screen.findByRole('dialog');
    fireEvent.keyDown(help, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(document.activeElement).toBe(open);
  });

  it('closes from its own close button', async () => {
    render(<CRMOptionHelp code="stage" field={STAGE} chosen="pro" />);
    fireEvent.click(screen.getByRole('button', { name: 'Spiegazione delle fasi' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });
});

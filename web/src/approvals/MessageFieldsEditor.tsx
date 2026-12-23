import { useId, useState, type KeyboardEvent, type Ref } from 'react';
import { useTranslation } from 'react-i18next';
import { Pencil } from 'lucide-react';
import { ariaInvalid } from '../a11y/aria';
import { Spinner } from '../components/Spinner';
import { ApprovalValues } from './ApprovalValues';
import {
  blankFields,
  cancelEdit,
  saveEdit,
  withTexts,
  writeField,
  type MessageEdit,
} from './messageEdits';
import type { Approval } from './useApprovals';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';

interface EditButtonProps {
  readonly ref: Ref<HTMLButtonElement>;
  readonly reading: boolean;
  readonly disabled: boolean;
  readonly onOpen: () => void;
}

export function EditButton({ ref, reading, disabled, onOpen }: EditButtonProps) {
  const { t } = useTranslation();
  return (
    <Button
      ref={ref}
      type="button"
      variant="ghost"
      disabled={disabled}
      aria-busy={reading}
      onClick={onOpen}
      // Enter still held from Save would open the fields again, and write in them.
      onKeyDown={(event) => {
        if (event.key === 'Enter' && event.repeat) event.preventDefault();
      }}
      className="me-auto px-2 text-[0.8125rem] text-text-muted hover:text-text"
    >
      {reading ? <Spinner /> : <Pencil aria-hidden="true" />}
      {t('approval.edit.open')}
    </Button>
  );
}

interface MessageFieldsEditorProps {
  readonly approval: Approval;
  readonly edit: MessageEdit;
  readonly onClosed: () => void;
}

/** A message's values with the ones the person may correct as fields, where they were shown. */
export function MessageFieldsEditor({ approval, edit, onClosed }: MessageFieldsEditorProps) {
  const { t } = useTranslation();
  const baseId = useId();
  const [checked, setChecked] = useState(false);
  const { whole = {}, draft = {} } = edit;
  const names = Object.keys(draft);
  const blank = checked ? blankFields(edit) : [];
  const idOf = (name: string) => `${baseId}-${String(names.indexOf(name))}`;

  function close(how: (token: string) => void) {
    how(approval.token);
    onClosed();
  }

  function save() {
    const [first] = blankFields(edit);
    if (first === undefined) {
      close(saveEdit);
      return;
    }
    setChecked(true);
    document.getElementById(idOf(first))?.focus();
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return;
    // During composition Escape is the input method's.
    // oxlint-disable-next-line typescript/no-deprecated -- Safari ends the composition before the key and only this code tells it.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    event.stopPropagation();
    close(cancelEdit);
  }

  const field = (name: string) => {
    if (!names.includes(name)) return undefined;
    const id = idOf(name);
    const invalid = blank.includes(name);
    const props = {
      id,
      value: draft[name] ?? '',
      'aria-invalid': ariaInvalid(invalid),
      ...(invalid ? { 'aria-describedby': `${id}-error` } : {}),
      onKeyDown,
      onChange: (event: { readonly target: { readonly value: string } }) => {
        writeField(approval.token, name, event.target.value);
      },
    };
    // The last text is the message's body. One before it that came as a line, such as a subject,
    // stays one.
    const isLine = name !== names.at(-1) && !(whole[name] ?? '').includes('\n');
    return {
      id,
      control: (
        <>
          {isLine ? (
            <Input {...props} className="bg-surface text-base md:text-sm" />
          ) : (
            <Textarea {...props} className="resize-y bg-surface" />
          )}
          {invalid ? (
            <p id={`${id}-error`} role="alert" className="pt-1 text-danger">
              {t('approval.edit.empty')}
            </p>
          ) : null}
        </>
      ),
    };
  };

  return (
    // Its styles in the thread are in responsive-containers.css.
    <div data-message-editor="" className="flex flex-col gap-1">
      <ApprovalValues approval={withTexts(approval, whole, draft)} field={field} />
      <div className="sticky bottom-(--message-bar-bottom,-1rem) flex justify-end gap-2 bg-surface-2 py-1">
        <Button
          type="button"
          variant="ghost"
          onKeyDown={onKeyDown}
          onClick={() => {
            close(cancelEdit);
          }}
          className="text-[0.8125rem] text-text-muted hover:text-text"
        >
          {t('approval.edit.cancel')}
        </Button>
        <Button
          type="button"
          variant="secondary"
          onKeyDown={onKeyDown}
          onClick={save}
          className="text-[0.8125rem]"
        >
          {t('approval.edit.save')}
        </Button>
      </div>
    </div>
  );
}

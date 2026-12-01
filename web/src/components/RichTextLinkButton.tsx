import { useId, useState } from 'react';
import type { Editor } from '@tiptap/react';
import { useTranslation } from 'react-i18next';
import { Link2 } from 'lucide-react';
import { ariaInvalid } from '@/a11y/aria';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

export interface RichTextLinkButtonProps {
  readonly editor: Editor;
  readonly className: string;
}

export function RichTextLinkButton({ editor, className }: RichTextLinkButtonProps) {
  const { t } = useTranslation();
  const inputId = useId();
  const errorId = useId();
  const [open, setOpen] = useState(false);
  const [href, setHref] = useState('');
  const [invalid, setInvalid] = useState(false);
  const active = editor.isActive('link');
  const label = t('richText.format.link');

  function openChange(next: boolean) {
    if (next) {
      const current: unknown = editor.getAttributes('link').href;
      setHref(typeof current === 'string' ? current : '');
      setInvalid(false);
    }
    setOpen(next);
  }

  function apply() {
    const target = href.trim();
    // The Link mark's own isAllowedUri decides (RichTextEditor configures it per format).
    if (!editor.can().setLink({ href: target })) {
      setInvalid(true);
      return;
    }
    const chain = editor.chain().focus().extendMarkRange('link');
    if (editor.state.selection.empty && !active) {
      chain.insertContent({
        type: 'text',
        text: target,
        marks: [{ type: 'link', attrs: { href: target } }],
      });
    } else {
      chain.setLink({ href: target });
    }
    chain.run();
    setOpen(false);
  }

  function remove() {
    editor.chain().focus().extendMarkRange('link').unsetLink().run();
    setOpen(false);
  }

  // No <form> here: the popover is portalled, but React still bubbles a submit through the
  // component tree, and the mail draft that hosts this editor sends on submit.
  return (
    <Popover open={open} onOpenChange={openChange}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label={label}
          aria-pressed={active}
          title={label}
          className={className}
        >
          <Link2 aria-hidden="true" className="size-4" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 space-y-2 p-3">
        <label htmlFor={inputId} className="text-xs text-text-muted">
          {t('richText.link.url')}
        </label>
        <Input
          id={inputId}
          value={href}
          inputMode="url"
          placeholder="https://"
          aria-invalid={ariaInvalid(invalid)}
          aria-describedby={invalid ? errorId : undefined}
          onChange={(event) => {
            setHref(event.target.value);
            setInvalid(false);
          }}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return;
            event.preventDefault();
            apply();
          }}
        />
        {invalid ? (
          <p id={errorId} role="alert" className="text-xs text-destructive">
            {t('richText.link.invalid')}
          </p>
        ) : null}
        <div className="flex justify-end gap-2">
          {active ? (
            <Button type="button" variant="outline" size="sm" onClick={remove}>
              {t('richText.link.remove')}
            </Button>
          ) : null}
          <Button type="button" size="sm" onClick={apply}>
            {t('richText.link.apply')}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { OPTION_COLORS, optionColor } from '../optionColors';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

/** An option's colour, chosen from Relaticle's palette: a swatch that opens the twelve. */
export function CRMOptionColor({
  value,
  label,
  onChange,
}: {
  readonly value: string | null;
  readonly label: string;
  readonly onChange: (hex: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const current = optionColor(value);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={label}
          title={current === undefined ? label : t(`crm.colors.${current.name}`)}
        >
          <span
            aria-hidden="true"
            className="size-4 rounded-full border border-border"
            style={{ background: current?.hex ?? 'transparent' }}
          />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="grid w-auto grid-cols-6 gap-1.5 p-2" aria-label={label}>
        {OPTION_COLORS.map((color) => (
          <button
            key={color.name}
            type="button"
            aria-label={t(`crm.colors.${color.name}`)}
            aria-pressed={color === current}
            className="size-7 rounded-full border-2 border-transparent outline-none focus-visible:ring-2 focus-visible:ring-ring aria-pressed:border-text"
            style={{ background: color.hex }}
            onClick={() => {
              onChange(color.hex);
              setOpen(false);
            }}
          />
        ))}
      </PopoverContent>
    </Popover>
  );
}

/** Relaticle's option palette (app/Enums/OptionColor.php): the only colours its option settings
 * accept. Each has a class that sets `--aura-option-color` (crm.css), which the board's column
 * header reads. */
export const OPTION_COLORS = [
  { name: 'red', hex: '#ff5454' },
  { name: 'orange', hex: '#f87614' },
  { name: 'amber', hex: '#f5a300' },
  { name: 'lime', hex: '#aabf29' },
  { name: 'green', hex: '#05d17e' },
  { name: 'cyan', hex: '#02b9eb' },
  { name: 'blue', hex: '#266df0' },
  { name: 'magenta', hex: '#db4beb' },
  { name: 'purple', hex: '#9b69ff' },
  { name: 'pink', hex: '#fa4b94' },
  { name: 'olive', hex: '#cfb701' },
  { name: 'gray', hex: '#a2a4a7' },
] as const;

export type OptionColor = (typeof OPTION_COLORS)[number];

export function optionColor(hex: string | null | undefined): OptionColor | undefined {
  const wanted = hex?.toLowerCase();
  return OPTION_COLORS.find((color) => color.hex === wanted);
}

/** The class that paints an element in an option's colour, or none for a colour off the palette. */
export function optionColorClass(hex: string | null | undefined): string | undefined {
  const color = optionColor(hex);
  return color === undefined ? undefined : `aura-option-${color.name}`;
}

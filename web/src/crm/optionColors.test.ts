import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { OPTION_COLORS, optionColorClass } from './optionColors';

const css = readFileSync(resolve(process.cwd(), 'src/crm/crm.css'), 'utf8');

describe('option colours', () => {
  it('give each palette colour a class that crm.css paints in the same hex', () => {
    for (const color of OPTION_COLORS)
      expect(css).toMatch(
        new RegExp(
          `\\.aura-option-${color.name}\\s*\\{\\s*--aura-option-color:\\s*${color.hex};\\s*\\}`,
        ),
      );
  });

  it('name a class only for a colour on the palette, in any case', () => {
    expect(optionColorClass('#05D17E')).toBe('aura-option-green');
    expect(optionColorClass('#123456')).toBeUndefined();
    expect(optionColorClass(null)).toBeUndefined();
  });
});

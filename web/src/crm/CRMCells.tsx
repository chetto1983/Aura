import type { CSSProperties } from 'react';
import type { ICellProps } from '@svar-ui/react-grid';
import { avatarHue, initials } from './crmModel';

/** A round avatar with a name's initials, in the colour that name always gets. */
export function CRMAvatar({
  name,
  size = 'md',
}: {
  readonly name: string;
  readonly size?: 'md' | 'lg';
}) {
  return (
    <span
      aria-hidden="true"
      className={`aura-crm-avatar ${size === 'lg' ? 'size-11 text-base' : 'size-8 text-xs'}`}
      style={{ '--aura-crm-hue': avatarHue(name) } as CSSProperties}
    >
      {initials(name)}
    </span>
  );
}

/** A deal's stage in the list, with the colour its column has on the pipeline. */
export function CRMStageCell({ row }: ICellProps) {
  const { stage, stage_color } = row as unknown as {
    readonly stage: string;
    readonly stage_color: string;
  };
  return (
    <span className={`flex min-w-0 items-center gap-2 ${stage_color}`}>
      {stage_color !== '' && <span aria-hidden="true" className="aura-crm-dot" />}
      <span className="truncate">{stage}</span>
    </span>
  );
}

/** The name column of contacts and companies: the avatar, the name with its badges, and the
 * second line (a person's role at their company, a company's domain), as Atomic CRM lists them. */
export function CRMNameCell({ row }: ICellProps) {
  const { name, subtitle, badges } = row as unknown as {
    readonly name: string;
    readonly subtitle: string;
    readonly badges: readonly string[];
  };
  return (
    <span className="flex min-w-0 items-center gap-2.5">
      <CRMAvatar name={name} />
      <span className="flex min-w-0 flex-col leading-tight">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate font-medium text-text">{name}</span>
          {badges.map((badge) => (
            <span key={badge} className="aura-crm-badge shrink-0">
              {badge}
            </span>
          ))}
        </span>
        {subtitle !== '' && <span className="truncate text-xs text-text-muted">{subtitle}</span>}
      </span>
    </span>
  );
}

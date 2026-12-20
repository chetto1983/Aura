// providerApps.ts lists the OAuth client fields an admin sets once per managed provider. Aura hands
// each client to Posta, where members then connect Google and Microsoft accounts without typing
// one. Outlook.com asks for no tenant because it always uses `consumers`, the only one a personal
// account can use. `outlook.com` carries a dot, the i18next key separator, so its label key is
// `outlookCom`.

export type ManagedProviderId = 'google' | 'microsoft365' | 'outlook.com';

export interface ProviderAppFieldDef {
  /** The request key the server reads. */
  readonly key: 'clientId' | 'clientSecret' | 'tenantId';
  readonly labelKey: string;
  readonly type: 'text' | 'password';
  readonly hintKey?: string;
}

export interface ProviderAppDef {
  readonly id: ManagedProviderId;
  readonly labelKey: string;
  readonly fields: readonly ProviderAppFieldDef[];
}

const F = 'settings.mail.providerApps.fields';
const P = 'settings.mail.providerApps.providers';

export const PROVIDER_APPS: readonly ProviderAppDef[] = [
  {
    id: 'google',
    labelKey: `${P}.google`,
    fields: [
      { key: 'clientId', labelKey: `${F}.clientId`, type: 'text' },
      { key: 'clientSecret', labelKey: `${F}.clientSecret`, type: 'password' },
    ],
  },
  {
    id: 'microsoft365',
    labelKey: `${P}.microsoft365`,
    fields: [
      { key: 'tenantId', labelKey: `${F}.tenantId`, type: 'text', hintKey: `${F}.tenantIdHint` },
      { key: 'clientId', labelKey: `${F}.clientId`, type: 'text' },
    ],
  },
  {
    id: 'outlook.com',
    labelKey: `${P}.outlookCom`,
    fields: [{ key: 'clientId', labelKey: `${F}.clientId`, type: 'text' }],
  },
];

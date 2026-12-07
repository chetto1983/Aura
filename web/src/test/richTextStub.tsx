// Tiptap needs a DOM jsdom only half-supports: a test about what the CRM panel sends mocks the rich
// text surface with this textarea, which speaks the same props (as SkillEditor.test.tsx does).
// Use: vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub')).
export function RichTextEditor({
  value,
  onChange,
  label,
  readOnly,
}: {
  readonly value: string;
  readonly onChange: (html: string) => void;
  readonly label: string;
  readonly readOnly?: boolean;
}) {
  return readOnly === true ? (
    <div>{value}</div>
  ) : (
    <textarea
      aria-label={label}
      defaultValue={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}

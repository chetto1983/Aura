import { CRMFileLinks } from './CRMFileLinks';
import { absoluteMediaLinks } from './crmMedia';
import { htmlWithImagesNamed } from '@/components/mailHtml';
import { RichTextEditor } from '@/components/RichTextEditor';

/** A CRM rich text as stored, read only. The editor keeps no image, so each is named in its
 * place, as a link to its file. */
export function CRMRichText({
  value,
  label,
  className,
}: {
  readonly value: string;
  readonly label: string;
  readonly className: string;
}) {
  return (
    <CRMFileLinks>
      <RichTextEditor
        readOnly
        format="html"
        value={htmlWithImagesNamed(absoluteMediaLinks(value))}
        onChange={() => undefined}
        label={label}
        contentClassName={`${className} [&_a]:text-text [&_a]:underline`}
      />
    </CRMFileLinks>
  );
}

/** The CRM's files, under crm.files: one attached to a rich text, and a contact's vCard. */
export const filesEn = {
  attach: 'Attach a file',
  vcard: 'Download vCard',
  attaching: 'Attaching {{name}}...',
  errors: {
    crm_file_too_large: 'The file is over the CRM’s 10 MB limit.',
    invalid_file: 'That file cannot be sent: check its name.',
    crm_unreadable: 'The CRM answered in a way the cockpit cannot read.',
  },
};

export const filesIt: typeof filesEn = {
  attach: 'Allega un file',
  vcard: 'Scarica vCard',
  attaching: 'Allego {{name}}...',
  errors: {
    crm_file_too_large: 'Il file supera il limite del CRM, 10 MB.',
    invalid_file: 'Questo file non si può inviare: controlla il nome.',
    crm_unreadable: 'Il CRM ha risposto in un modo che il cockpit non sa leggere.',
  },
};

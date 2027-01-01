import { useTranslation } from 'react-i18next';
import { ApprovalAnswers, CardAlert } from './ApprovalAnswers';
import { ApprovalValues } from './ApprovalValues';
import { EditButton, MessageFieldsEditor } from './MessageFieldsEditor';
import { openEdit } from './messageEdits';
import type { Approval } from './useApprovals';
import type { CorrectedAnswer } from './useCorrectedAnswer';
import { useEditFocus } from './useEditFocus';

interface OpenApprovalProps {
  /** As the server lists it. */
  readonly approval: Approval;
  readonly given: CorrectedAnswer;
  readonly panelId: string;
  /** False once it was decided: its values alone are left. */
  readonly waiting: boolean;
  /** The pause after it opened is over. */
  readonly rested: boolean;
  /** Its answers may be given. */
  readonly armed: boolean;
  readonly onFieldsClosed: () => void;
}

/** What an open approval shows, in the thread's card and in the side panel: its values, or its
 *  fields while they are corrected, then its answers. */
export function OpenApproval({
  approval,
  given: { edit, answer, corrected, writing: fieldsOpen },
  panelId,
  waiting,
  rested,
  armed,
  onFieldsClosed,
}: OpenApprovalProps) {
  const { t } = useTranslation();
  const writing = waiting && fieldsOpen;
  const { panel, pencil, moves } = useEditFocus(writing);
  return (
    <>
      <div id={panelId} ref={panel}>
        {writing ? (
          <MessageFieldsEditor
            approval={approval}
            edit={edit}
            onClosed={() => {
              moves();
              onFieldsClosed();
            }}
          />
        ) : (
          <ApprovalValues approval={waiting ? corrected : approval} waiting={waiting} />
        )}
      </div>
      {waiting && edit.failed ? <CardAlert>{t('approval.edit.loadError')}</CardAlert> : null}
      {waiting ? (
        <ApprovalAnswers
          approval={corrected}
          answer={answer}
          armed={armed && !writing}
          edit={
            writing || (corrected.message?.fields ?? []).length === 0 ? null : (
              <EditButton
                ref={pencil}
                reading={edit.reading}
                disabled={!rested || answer.busy}
                onOpen={() => {
                  moves();
                  answer.dismissError();
                  void openEdit(approval.token);
                }}
              />
            )
          }
        />
      ) : null}
    </>
  );
}

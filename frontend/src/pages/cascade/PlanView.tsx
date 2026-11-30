import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Alert, Spin } from 'antd';

import type { CascadeNote, CascadePlan } from '@/schemas/cascade';

export function noteText(
  t: TFunction,
  group: 'actions' | 'notes' | 'problems',
  note: { code: string; params?: Record<string, string> | null },
): string {
  return t(`pages.cascade.${group}.${note.code}`, note.params ?? {});
}

export function NoteAlerts({ notes, type }: { notes: CascadeNote[]; type: 'error' | 'warning' }) {
  const { t } = useTranslation();
  if (notes.length === 0) return null;
  return (
    <div className="cascade-alerts">
      {notes.map((note, index) => (
        <Alert
          key={`${note.code}-${index}`}
          type={type}
          showIcon
          title={noteText(t, 'notes', note)}
        />
      ))}
    </div>
  );
}

export default function PlanView({
  plan,
  loading,
}: {
  plan: CascadePlan | null;
  loading: boolean;
}) {
  const { t } = useTranslation();
  if (loading || !plan) {
    return (
      <Spin spinning={loading} aria-live="off">
        <div style={{ minHeight: 200 }} />
      </Spin>
    );
  }
  return (
    <>
      <NoteAlerts notes={plan.blockers} type="error" />
      <NoteAlerts notes={plan.warnings} type="warning" />
      {plan.blockers.length === 0 && (
        <ol className="cascade-plan">
          {plan.actions.map((action, index) => (
            <li key={`${action.code}-${index}`}>{noteText(t, 'actions', action)}</li>
          ))}
        </ol>
      )}
    </>
  );
}

import { type FormEvent, type ReactNode, useState } from 'react';
import { useTranslation } from '@rovo/i18n';
import { Button, Dialog, Field, inputClass } from '@rovo/ui';

export interface ReasonValue {
  reasonCode: string;
  text: string;
}

export interface ReasonDialogProps {
  title: ReactNode;
  description?: ReactNode;
  /** Reason codes to choose from; omit for a free-text reason only. */
  codes?: { value: string; label: string }[];
  /** Label and hint of the text box. */
  textLabel: string;
  textHint?: string;
  /** Minimum length of the text (0 = optional). With codes, text is required only for OTHER. */
  minLength: number;
  confirmLabel: string;
  danger?: boolean;
  pending: boolean;
  /** Translated error from the last attempt, shown above the buttons. */
  error?: string | null;
  /** Extra controls between the text box and the buttons. */
  children?: ReactNode;
  onConfirm: (value: ReasonValue) => void;
  onClose: () => void;
}

/** Confirm a review decision with a reason code and/or a note the owner will read. */
export function ReasonDialog(props: ReasonDialogProps) {
  const { t } = useTranslation(['admin', 'common']);
  const { codes, minLength } = props;
  const [reasonCode, setReasonCode] = useState('');
  const [text, setText] = useState('');
  const [errors, setErrors] = useState<{ code?: string; text?: string }>({});

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const next: { code?: string; text?: string } = {};
    if (codes && !reasonCode) next.code = t('admin:restaurantActions.fieldErrors.REQUIRED');
    const needText = codes ? reasonCode === 'OTHER' : minLength > 0;
    const trimmed = text.trim();
    if (needText && !trimmed) next.text = t('admin:restaurantActions.fieldErrors.REQUIRED');
    else if (trimmed && trimmed.length < minLength)
      next.text = t('admin:restaurantActions.fieldErrors.TOO_SHORT');
    else if (trimmed.length > 500) next.text = t('admin:restaurantActions.fieldErrors.TOO_LONG');
    setErrors(next);
    if (next.code || next.text) return;
    props.onConfirm({ reasonCode, text: trimmed });
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose();
      }}
      title={props.title}
      description={props.description}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        {codes && (
          <Field label={t('admin:restaurantActions.reasonCode')} error={errors.code}>
            {(field) => (
              <select
                {...field}
                className={inputClass}
                value={reasonCode}
                onChange={(e) => setReasonCode(e.target.value)}
              >
                <option value="">{t('admin:restaurantActions.reasonPlaceholder')}</option>
                {codes.map((c) => (
                  <option key={c.value} value={c.value}>
                    {c.label}
                  </option>
                ))}
              </select>
            )}
          </Field>
        )}
        <Field label={props.textLabel} hint={props.textHint} error={errors.text}>
          {(field) => (
            <textarea
              {...field}
              className={`${inputClass} min-h-24 py-2`}
              value={text}
              maxLength={500}
              onChange={(e) => setText(e.target.value)}
            />
          )}
        </Field>
        {props.children}
        {props.error && (
          <p role="alert" className="font-medium text-danger">
            {props.error}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={props.onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button
            type="submit"
            variant={props.danger ? 'danger' : 'primary'}
            loading={props.pending}
          >
            {props.confirmLabel}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

export function ConfirmDialog({
  title,
  description,
  confirmLabel,
  pending,
  error,
  danger,
  children,
  onConfirm,
  onClose,
}: {
  title: ReactNode;
  description?: ReactNode;
  confirmLabel: string;
  pending: boolean;
  error?: string | null;
  danger?: boolean;
  children?: ReactNode;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation('common');
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={title}
      description={description}
      footer={
        <>
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('actions.cancel')}
          </Button>
          <Button
            type="button"
            variant={danger ? 'danger' : 'primary'}
            loading={pending}
            onClick={onConfirm}
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      {children}
      {error && (
        <p role="alert" className="font-medium text-danger">
          {error}
        </p>
      )}
    </Dialog>
  );
}

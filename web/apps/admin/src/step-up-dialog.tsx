import { useMutation } from '@tanstack/react-query';
import { type FormEvent, useState } from 'react';
import { type ApiError, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { useTranslation } from '@rovo/i18n';
import { Button, Dialog, OtpInput } from '@rovo/ui';

/** TOTP prompt that confirms a step-up (POST /auth/admin/step-up). */
export function StepUpDialog({
  onConfirmed,
  onCancel,
}: {
  onConfirmed: () => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation(['admin', 'errors', 'common']);
  const { api } = useApiClient();
  const [code, setCode] = useState('');
  const confirm = useMutation<unknown, ApiError, string>({
    mutationFn: (totp) => unwrap(api.POST('/auth/admin/step-up', { body: { totp } })),
    onSuccess: onConfirmed,
    onError: () => setCode(''),
  });
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (code.length === 6) confirm.mutate(code);
  };
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onCancel();
      }}
      title={t('admin:stepUp.title')}
      description={t('admin:stepUp.body')}
    >
      <form
        noValidate
        onSubmit={onSubmit}
        className="flex flex-col gap-4"
        data-testid="step-up-form"
      >
        <OtpInput
          label={t('admin:stepUp.code')}
          value={code}
          onValueChange={setCode}
          webOtp={false}
          autoComplete="one-time-code"
          error={confirm.error ? t([`errors:${confirm.error.code}`, 'errors:generic']) : undefined}
        />
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onCancel}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" loading={confirm.isPending} disabled={code.length !== 6}>
            {t('admin:stepUp.confirm')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

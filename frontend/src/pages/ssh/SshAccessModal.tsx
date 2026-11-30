import { useEffect } from 'react';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Checkbox, Col, Form, Input, InputNumber, Modal, Radio, Row, message } from 'antd';

import { FormField, rhfZodValidate } from '@/components/form/rhf';
import { useCascadeActions } from '@/api/queries/useCascade';
import { SshAccessFormSchema, type SshAccess, type SshAccessInput } from '@/schemas/cascade';

interface SshAccessModalProps {
  open: boolean;
  access: SshAccess | null;
  defaults?: Partial<SshAccessInput>;
  onClose: () => void;
  onSaved?: (id: number, values: SshAccessInput) => void;
}

const EMPTY: SshAccessInput = {
  name: '',
  host: '',
  port: 22,
  username: 'root',
  authType: 'password',
  secret: '',
  passphrase: '',
  sudoPassword: '',
  clearSudoPassword: false,
};

function initialValues(
  access: SshAccess | null,
  defaults: Partial<SshAccessInput> | undefined,
): SshAccessInput {
  if (!access) return { ...EMPTY, ...defaults };
  return {
    ...EMPTY,
    name: access.name,
    host: access.host,
    port: access.port,
    username: access.username,
    authType: access.authType,
  };
}

export default function SshAccessModal({
  open,
  access,
  defaults,
  onClose,
  onSaved,
}: SshAccessModalProps) {
  const { t } = useTranslation();
  const { saveSsh } = useCascadeActions();
  const [messageApi, messageContextHolder] = message.useMessage();
  const methods = useForm<SshAccessInput>({ defaultValues: initialValues(access, defaults) });
  const authType = useWatch({ control: methods.control, name: 'authType' });
  const clearingSudoPassword = useWatch({ control: methods.control, name: 'clearSudoPassword' });
  const keepsSecret = access !== null && access.authType === authType;

  const defaultName = defaults?.name;
  const defaultHost = defaults?.host;
  useEffect(() => {
    if (open) methods.reset(initialValues(access, { name: defaultName, host: defaultHost }));
  }, [open, access, defaultName, defaultHost, methods]);

  const submit = async (values: SshAccessInput) => {
    if (!keepsSecret && values.secret.trim() === '') {
      messageApi.error(t('pages.sshAccess.required'));
      return;
    }
    const id = await saveSsh(access?.id ?? null, values);
    if (id !== null) {
      onSaved?.(id, values);
      onClose();
    }
  };

  const secretPlaceholder = keepsSecret ? t('pages.sshAccess.unchanged') : undefined;

  return (
    <Modal
      open={open}
      title={access ? access.name : t('pages.sshAccess.newTitle')}
      okText={t('save')}
      cancelText={t('cancel')}
      onOk={methods.handleSubmit(submit)}
      onCancel={onClose}
      destroyOnHidden
    >
      {messageContextHolder}
      <FormProvider {...methods}>
        <Form layout="vertical">
          <FormField
            name="name"
            label={t('pages.sshAccess.name')}
            required
            rules={{ validate: rhfZodValidate(SshAccessFormSchema.shape.name) }}
          >
            <Input autoComplete="off" />
          </FormField>
          <Row gutter={12}>
            <Col xs={24} sm={16}>
              <FormField name="host" label={t('pages.sshAccess.host')}>
                <Input autoComplete="off" placeholder={t('pages.sshAccess.optional')} />
              </FormField>
            </Col>
            <Col xs={24} sm={8}>
              <FormField
                name="port"
                label={t('pages.sshAccess.port')}
                rules={{ validate: rhfZodValidate(SshAccessFormSchema.shape.port) }}
              >
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </FormField>
            </Col>
          </Row>
          <FormField
            name="username"
            label={t('pages.sshAccess.username')}
            required
            rules={{ validate: rhfZodValidate(SshAccessFormSchema.shape.username) }}
          >
            <Input autoComplete="off" />
          </FormField>
          <FormField name="authType" label={t('pages.sshAccess.authType')}>
            <Radio.Group
              optionType="button"
              options={[
                { value: 'password', label: t('pages.sshAccess.password') },
                { value: 'key', label: t('pages.sshAccess.privateKey') },
              ]}
            />
          </FormField>
          {authType === 'password' ? (
            <FormField name="secret" label={t('pages.sshAccess.password')}>
              <Input.Password autoComplete="new-password" placeholder={secretPlaceholder} />
            </FormField>
          ) : (
            <>
              <FormField name="secret" label={t('pages.sshAccess.privateKey')}>
                <Input.TextArea
                  rows={6}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={secretPlaceholder ?? '-----BEGIN OPENSSH PRIVATE KEY-----'}
                />
              </FormField>
              <FormField name="passphrase" label={t('pages.sshAccess.passphrase')}>
                <Input.Password autoComplete="new-password" />
              </FormField>
            </>
          )}
          <FormField name="sudoPassword" label={t('pages.sshAccess.sudoPassword')}>
            <Input.Password
              autoComplete="new-password"
              disabled={clearingSudoPassword}
              placeholder={t(access ? 'pages.sshAccess.unchanged' : 'pages.sshAccess.optional')}
            />
          </FormField>
          {access && (
            <Checkbox
              checked={clearingSudoPassword}
              onChange={(event) => {
                const checked = event.target.checked;
                if (checked) methods.setValue('sudoPassword', '');
                methods.setValue('clearSudoPassword', checked);
              }}
            >
              {t('pages.sshAccess.clearSudoPassword')}
            </Checkbox>
          )}
        </Form>
      </FormProvider>
    </Modal>
  );
}

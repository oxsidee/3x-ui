import { useState } from 'react';
import { useFormContext } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Button, Form, Select, Space } from 'antd';
import { PlusOutlined } from '@ant-design/icons';

import { FormField } from '@/components/form/rhf';
import { useSshAccesses } from '@/api/queries/useCascade';
import type { SshAccess, SshAccessInput } from '@/schemas/cascade';
import SshAccessModal from '../ssh/SshAccessModal';

interface SshAccessFieldProps {
  defaults: Partial<SshAccessInput>;
  onPick?: (host: string, id: number) => void;
}

function accessLabel(access: SshAccess): string {
  const host = access.host ? `@${access.host}` : '';
  return `${access.name} · ${access.username}${host}`;
}

export function SshJumpField({ targetId }: { targetId: number }) {
  const { t } = useTranslation();
  const { data: accesses = [] } = useSshAccesses();
  const options = accesses
    .filter((access) => access.host && access.id !== targetId)
    .map((access) => ({ value: access.id, label: accessLabel(access) }));

  return (
    <FormField name="sshJumpAccessId" label={t('pages.cascade.fields.sshJumpAccess')}>
      <Select
        allowClear
        aria-label={t('pages.cascade.fields.sshJumpAccess')}
        placeholder={t('pages.cascade.fields.sshJumpAutomatic')}
        options={options}
      />
    </FormField>
  );
}

export default function SshAccessField({ defaults, onPick }: SshAccessFieldProps) {
  const { t } = useTranslation();
  const { data: accesses = [] } = useSshAccesses();
  const { setValue } = useFormContext<{ sshAccessId: number }>();
  const [creating, setCreating] = useState(false);

  return (
    <>
      <Form.Item label={t('pages.cascade.fields.sshAccess')} required>
        <Space.Compact style={{ width: '100%' }}>
          <FormField
            name="sshAccessId"
            noStyle
            transform={{ input: (value) => value || undefined }}
            onAfterChange={(id) => {
              const picked = accesses.find((access) => access.id === id);
              if (picked) onPick?.(picked.host, picked.id);
            }}
          >
            <Select
              aria-label={t('pages.cascade.fields.sshAccess')}
              style={{ flex: 1 }}
              options={accesses.map((access) => ({ value: access.id, label: accessLabel(access) }))}
            />
          </FormField>
          <Button icon={<PlusOutlined aria-hidden />} onClick={() => setCreating(true)}>
            {t('pages.cascade.fields.newAccess')}
          </Button>
        </Space.Compact>
      </Form.Item>
      <SshAccessModal
        open={creating}
        access={null}
        defaults={defaults}
        onClose={() => setCreating(false)}
        onSaved={(id, values) => {
          setValue('sshAccessId', id, { shouldDirty: true });
          onPick?.(values.host.trim(), id);
        }}
      />
    </>
  );
}

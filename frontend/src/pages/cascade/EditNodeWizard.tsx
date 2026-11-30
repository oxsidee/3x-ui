import { useEffect, useState } from 'react';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Button, Checkbox, Col, Form, Input, InputNumber, Row, Spin } from 'antd';

import { FormField, rhfZodValidate } from '@/components/form/rhf';
import { useCascadeActions, useCascadeEditForm, useCascadeJob } from '@/api/queries/useCascade';
import {
  EditNodeFormSchema,
  type CascadeEditForm,
  type CascadePlan,
  type EditNodeValues,
} from '@/schemas/cascade';
import WizardFrame from './WizardFrame';
import SshAccessField from './SshAccessField';
import PlanView from './PlanView';
import JobView from './JobView';
import { buildEditRequest, initialEditValues, needsServerAccess } from './editRequest';

interface EditNodeWizardProps {
  nodeId: number;
  onClose: () => void;
}

type Stage = 'params' | 'server' | 'check' | 'apply';

function EditSteps({ form, onClose }: { form: CascadeEditForm; onClose: () => void }) {
  const { t } = useTranslation();
  const { planEdit, edit } = useCascadeActions();
  const { data: job } = useCascadeJob();
  const methods = useForm<EditNodeValues>({ defaultValues: initialEditValues(form) });
  const values = useWatch({ control: methods.control }) as EditNodeValues;
  const [stage, setStage] = useState<Stage>('params');
  const [plan, setPlan] = useState<CascadePlan | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    methods.reset(initialEditValues(form));
  }, [form, methods]);

  const ready = EditNodeFormSchema.safeParse(values).success;
  const request = ready ? buildEditRequest(form, values) : null;
  const server = request !== null && needsServerAccess(request);
  const stages: Stage[] = server
    ? ['params', 'server', 'check', 'apply']
    : ['params', 'check', 'apply'];
  const titles: Record<Stage, string> = {
    params: t('pages.cascade.wizard.params'),
    server: t('pages.cascade.wizard.server'),
    check: t('pages.cascade.wizard.check'),
    apply: t('pages.cascade.wizard.apply'),
  };
  const current = stages.indexOf(stage);

  const loadPlan = async () => {
    if (!request) return;
    setStage('check');
    setPlan(null);
    setBusy(true);
    setPlan(await planEdit(request));
    setBusy(false);
  };

  const start = async () => {
    if (!request) return;
    setBusy(true);
    const started = await edit(request);
    setBusy(false);
    if (started) setStage('apply');
  };

  const next = () => {
    if (stage === 'check') return start();
    const following = stages[current + 1];
    if (following === 'check') return loadPlan();
    setStage(following);
    return undefined;
  };

  const complete: Record<Stage, boolean> = {
    params: ready,
    server: values.sshAccessId > 0,
    check: plan !== null && plan.blockers.length === 0,
    apply: false,
  };

  const footer =
    stage === 'apply' ? (
      <>
        <Button disabled={job?.status !== 'failed'} onClick={() => setStage('params')}>
          {t('pages.cascade.wizard.back')}
        </Button>
        <Button type="primary" onClick={onClose}>
          {t('pages.cascade.wizard.close')}
        </Button>
      </>
    ) : (
      <>
        <Button
          disabled={current === 0 || busy}
          onClick={() => setStage(stages[current - 1] ?? 'params')}
        >
          {t('pages.cascade.wizard.back')}
        </Button>
        <Button type="primary" disabled={!complete[stage]} loading={busy} onClick={next}>
          {stage === 'check' ? t('pages.cascade.wizard.start') : t('pages.cascade.wizard.next')}
        </Button>
      </>
    );

  const { shape } = EditNodeFormSchema;

  return (
    <WizardFrame
      open
      title={`${t('pages.cascade.editNode')}: ${form.name}`}
      steps={stages.map((item) => titles[item])}
      current={current}
      footer={footer}
      onClose={onClose}
    >
      <FormProvider {...methods}>
        <Form layout="vertical">
          {stage === 'params' && (
            <>
              <Row gutter={12}>
                <Col xs={24} sm={8}>
                  <FormField
                    name="name"
                    label={t('pages.cascade.fields.nodeName')}
                    rules={{ validate: rhfZodValidate(shape.name) }}
                  >
                    <Input aria-label={t('pages.cascade.fields.nodeName')} />
                  </FormField>
                </Col>
                <Col xs={24} sm={10}>
                  <FormField
                    name="address"
                    label={t('pages.cascade.fields.address')}
                    rules={{ validate: rhfZodValidate(shape.address) }}
                  >
                    <Input aria-label={t('pages.cascade.fields.address')} />
                  </FormField>
                </Col>
                <Col xs={24} sm={6}>
                  <FormField
                    name="panelPort"
                    label={t('pages.cascade.fields.panelPort')}
                    transform={{ output: (value) => value ?? form.panelPort }}
                  >
                    <InputNumber
                      aria-label={t('pages.cascade.fields.panelPort')}
                      style={{ width: '100%' }}
                      min={1}
                      max={65535}
                    />
                  </FormField>
                </Col>
              </Row>

              {form.peers.length > 0 && (
                <FormField
                  name="peerIds"
                  label={t(
                    form.role === 'bridge'
                      ? 'pages.cascade.fields.exits'
                      : 'pages.cascade.fields.bridges',
                  )}
                >
                  <Checkbox.Group
                    options={form.peers.map((peer) => ({ value: peer.id, label: peer.name }))}
                  />
                </FormField>
              )}

              {form.connections.map((connection, index) => (
                <fieldset key={connection.key} className="cascade-connection">
                  <legend>
                    {connection.name}
                    <span className="cascade-hop">{connection.bridges.join(', ')}</span>
                    {connection.fronted && <span className="cascade-hop">CDN</span>}
                  </legend>
                  <Row gutter={12}>
                    <Col xs={24} sm={10}>
                      <FormField
                        name={['connections', index, 'name']}
                        label={t('pages.cascade.fields.connectionName')}
                      >
                        <Input
                          aria-label={`${t('pages.cascade.fields.connectionName')}: ${connection.name}`}
                        />
                      </FormField>
                    </Col>
                    <Col xs={24} sm={6}>
                      <FormField
                        name={['connections', index, 'port']}
                        label={t('pages.cascade.fields.port')}
                        transform={{ output: (value) => value ?? connection.port }}
                      >
                        <InputNumber
                          aria-label={`${t('pages.cascade.fields.port')}: ${connection.name}`}
                          style={{ width: '100%' }}
                          min={1}
                          max={65535}
                          disabled={connection.fronted}
                        />
                      </FormField>
                    </Col>
                    <Col xs={24} sm={8}>
                      <FormField
                        name={['connections', index, 'sni']}
                        label={t('pages.cascade.fields.sni')}
                      >
                        <Input
                          aria-label={`${t('pages.cascade.fields.sni')}: ${connection.name}`}
                          disabled={connection.sni === ''}
                        />
                      </FormField>
                    </Col>
                  </Row>
                </fieldset>
              ))}

              {form.entrySni !== '' && (
                <FormField name="entrySni" label={t('pages.cascade.fields.entrySni')}>
                  <Input aria-label={t('pages.cascade.fields.entrySni')} />
                </FormField>
              )}
            </>
          )}

          {stage === 'server' && (
            <SshAccessField defaults={{ name: values.name, host: values.address }} />
          )}
        </Form>
      </FormProvider>

      {stage === 'check' && <PlanView plan={plan} loading={busy && !plan} />}

      {stage === 'apply' && job && <JobView job={job} />}
    </WizardFrame>
  );
}

export default function EditNodeWizard({ nodeId, onClose }: EditNodeWizardProps) {
  const { t } = useTranslation();
  const { data, error } = useCascadeEditForm(nodeId);

  if (data) return <EditSteps form={data} onClose={onClose} />;
  return (
    <WizardFrame
      open
      title={t('pages.cascade.editNode')}
      steps={[t('pages.cascade.wizard.params')]}
      current={0}
      footer={<Button onClick={onClose}>{t('pages.cascade.wizard.close')}</Button>}
      onClose={onClose}
    >
      {error ? error.message : <Spin />}
    </WizardFrame>
  );
}

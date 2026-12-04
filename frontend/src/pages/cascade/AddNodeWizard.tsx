import { useState } from 'react';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Button, Checkbox, Col, Form, Input, InputNumber, Row, Select } from 'antd';

import { FormField } from '@/components/form/rhf';
import { useCascadeActions, useCascadeJob } from '@/api/queries/useCascade';
import {
  AddNodeFormSchema,
  type AddNodeRequest,
  type CascadeOverview,
  type CascadePlan,
} from '@/schemas/cascade';
import WizardFrame from './WizardFrame';
import SshAccessField, { SshJumpField } from './SshAccessField';
import PlanView from './PlanView';
import JobView from './JobView';

interface AddNodeWizardProps {
  open: boolean;
  overview: CascadeOverview;
  onClose: () => void;
}

const INITIAL: AddNodeRequest = {
  role: 'exit',
  templateNodeId: 0,
  name: '',
  connectionName: '',
  sshAccessId: 0,
  address: '',
  panelPort: 2053,
  bridgeNodeIds: [],
  extraInboundIds: [],
};

function Chain({ highlight }: { highlight: 'bridge' | 'exit' }) {
  const { t } = useTranslation();
  return (
    <span className="cascade-chain" aria-hidden="true">
      <i>{t('pages.cascade.chain.client')}</i>→
      <i className={highlight === 'bridge' ? 'is-new' : ''}>{t('pages.cascade.chain.bridge')}</i>→
      <i className={highlight === 'exit' ? 'is-new' : ''}>{t('pages.cascade.chain.exit')}</i>→
      <i>{t('pages.cascade.chain.internet')}</i>
    </span>
  );
}

export default function AddNodeWizard({ open, overview, onClose }: AddNodeWizardProps) {
  const { t } = useTranslation();
  const { planAdd, add } = useCascadeActions();
  const { data: job } = useCascadeJob();
  const methods = useForm<AddNodeRequest>({ defaultValues: INITIAL });
  const request = useWatch({ control: methods.control }) as AddNodeRequest;
  const [step, setStep] = useState(0);
  const [plan, setPlan] = useState<CascadePlan | null>(null);
  const [busy, setBusy] = useState(false);

  const templates = overview.nodes.filter((node) => node.role === request.role);
  const template = overview.nodes.find((node) => node.id === request.templateNodeId);
  const bridges = overview.nodes.filter(
    (node) => node.role === 'bridge' && template?.bridges.includes(node.name),
  );
  const templateConnections = overview.inbounds.filter(
    (inbound) => inbound.nodeId === request.templateNodeId,
  );
  const extras = templateConnections.filter((inbound) => inbound.role !== 'relay');

  const selectRole = (role: AddNodeRequest['role']) => {
    methods.setValue('role', role);
    methods.setValue('templateNodeId', 0);
    methods.setValue('connectionName', '');
  };

  const selectTemplate = (id: unknown) => {
    methods.setValue('bridgeNodeIds', []);
    methods.setValue(
      'extraInboundIds',
      overview.inbounds
        .filter((inbound) => inbound.nodeId === id && inbound.role !== 'relay' && inbound.enable)
        .map((inbound) => inbound.id),
    );
  };

  const steps = [
    t('pages.cascade.wizard.type'),
    t('pages.cascade.wizard.template'),
    t('pages.cascade.wizard.server'),
    t('pages.cascade.wizard.check'),
    t('pages.cascade.wizard.install'),
  ];

  const { shape } = AddNodeFormSchema;
  const complete = [
    true,
    shape.templateNodeId.safeParse(request.templateNodeId).success &&
      (request.role === 'bridge' || request.connectionName.trim() !== ''),
    shape.name.safeParse(request.name).success &&
      shape.sshAccessId.safeParse(request.sshAccessId).success &&
      shape.address.safeParse(request.address).success,
    plan !== null && plan.blockers.length === 0,
    false,
  ];

  const loadPlan = async () => {
    setStep(3);
    setPlan(null);
    setBusy(true);
    setPlan(await planAdd(methods.getValues()));
    setBusy(false);
  };

  const start = async () => {
    setBusy(true);
    const started = await add(methods.getValues());
    setBusy(false);
    if (started) setStep(4);
  };

  const close = () => {
    setStep(0);
    setPlan(null);
    methods.reset(INITIAL);
    onClose();
  };

  const next = () => {
    if (step === 2) return loadPlan();
    if (step === 3) return start();
    setStep(step + 1);
    return undefined;
  };

  const footer =
    step === 4 ? (
      <>
        <Button disabled={job?.status !== 'failed'} onClick={() => setStep(2)}>
          {t('pages.cascade.wizard.back')}
        </Button>
        <Button type="primary" onClick={close}>
          {t('pages.cascade.wizard.close')}
        </Button>
      </>
    ) : (
      <>
        <Button disabled={step === 0 || busy} onClick={() => setStep(step - 1)}>
          {t('pages.cascade.wizard.back')}
        </Button>
        <Button type="primary" disabled={!complete[step]} loading={busy} onClick={next}>
          {step === 3 ? t('pages.cascade.wizard.start') : t('pages.cascade.wizard.next')}
        </Button>
      </>
    );

  return (
    <WizardFrame
      open={open}
      title={t('pages.cascade.addNode')}
      steps={steps}
      current={step}
      footer={footer}
      onClose={close}
    >
      <FormProvider {...methods}>
        <Form layout="vertical">
          {step === 0 && (
            <div className="cascade-roles" role="radiogroup" aria-label={steps[0]}>
              {(['bridge', 'exit'] as const).map((role) => (
                <button
                  key={role}
                  type="button"
                  role="radio"
                  aria-checked={request.role === role}
                  className={`cascade-role ${request.role === role ? 'is-active' : ''}`}
                  onClick={() => selectRole(role)}
                >
                  <strong>{t(`pages.cascade.role.${role}`)}</strong>
                  <Chain highlight={role} />
                  <span className="cascade-role-note">{t(`pages.cascade.roleNote.${role}`)}</span>
                </button>
              ))}
            </div>
          )}

          {step === 1 && (
            <>
              <FormField
                name="templateNodeId"
                label={t('pages.cascade.fields.copyFrom')}
                required
                transform={{ input: (value) => value || undefined }}
                onAfterChange={selectTemplate}
              >
                <Select
                  aria-label={t('pages.cascade.fields.copyFrom')}
                  options={templates.map((node) => ({
                    value: node.id,
                    label: `${node.name} · ${node.address}`,
                  }))}
                />
              </FormField>
              {request.role === 'exit' && template && (
                <>
                  <FormField
                    name="connectionName"
                    label={t('pages.cascade.fields.connectionName')}
                    required
                  >
                    <Input
                      aria-label={t('pages.cascade.fields.connectionName')}
                      placeholder={t('pages.cascade.fields.connectionNameExample')}
                    />
                  </FormField>
                  <FormField
                    name="bridgeNodeIds"
                    label={t('pages.cascade.fields.bridges')}
                    transform={{
                      input: (value) =>
                        (value as number[]).length > 0 ? value : bridges.map((node) => node.id),
                    }}
                  >
                    <Checkbox.Group
                      options={bridges.map((node) => ({ value: node.id, label: node.name }))}
                    />
                  </FormField>
                  {extras.length > 0 && (
                    <FormField
                      name="extraInboundIds"
                      label={t('pages.cascade.fields.extraInbounds')}
                    >
                      <Checkbox.Group
                        options={extras.map((inbound) => ({
                          value: inbound.id,
                          label: `${inbound.remark} · ${inbound.port}`,
                        }))}
                      />
                    </FormField>
                  )}
                </>
              )}
              {request.role === 'bridge' && template && (
                <Form.Item label={t('pages.cascade.fields.connections')}>
                  {templateConnections.map((inbound) => (
                    <div key={inbound.id} className="cascade-route">
                      <span className="cascade-route-name">{inbound.remark}</span>
                      <span className="cascade-hop">{inbound.port}</span>
                      {inbound.exit && (
                        <>
                          <span className="cascade-arrow">→</span>
                          <span className="cascade-hop is-exit">{inbound.exit}</span>
                        </>
                      )}
                      {inbound.fronted && <span className="cascade-hop">CDN</span>}
                    </div>
                  ))}
                </Form.Item>
              )}
            </>
          )}

          {step === 2 && (
            <>
              <FormField name="name" label={t('pages.cascade.fields.nodeName')} required>
                <Input
                  aria-label={t('pages.cascade.fields.nodeName')}
                  placeholder={request.role === 'bridge' ? 'RU-2' : 'FR-1'}
                />
              </FormField>
              <SshAccessField
                defaults={{ name: request.name, host: request.address }}
                onPick={(host, id) => {
                  if (host) methods.setValue('address', host);
                  if (id === methods.getValues('sshJumpAccessId')) {
                    methods.resetField('sshJumpAccessId');
                  }
                }}
              />
              <SshJumpField targetId={request.sshAccessId} />
              <Row gutter={12}>
                <Col xs={24} sm={16}>
                  <FormField name="address" label={t('pages.cascade.fields.address')} required>
                    <Input aria-label={t('pages.cascade.fields.address')} />
                  </FormField>
                </Col>
                <Col xs={24} sm={8}>
                  <FormField
                    name="panelPort"
                    label={t('pages.cascade.fields.panelPort')}
                    transform={{ output: (value) => value ?? INITIAL.panelPort }}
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
            </>
          )}
        </Form>
      </FormProvider>

      {step === 3 && <PlanView plan={plan} loading={busy && !plan} />}

      {step === 4 && job && <JobView job={job} />}
    </WizardFrame>
  );
}

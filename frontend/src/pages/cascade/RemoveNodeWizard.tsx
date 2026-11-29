import { useState } from 'react';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Button, Checkbox, Form, Select } from 'antd';

import { FormField } from '@/components/form/rhf';
import { useCascadeActions, useCascadeJob, useSshAccesses } from '@/api/queries/useCascade';
import {
  RemoveNodeFormSchema,
  type CascadeOverview,
  type CascadePlan,
  type RemoveNodeRequest,
} from '@/schemas/cascade';
import WizardFrame from './WizardFrame';
import SshAccessField from './SshAccessField';
import PlanView from './PlanView';
import JobView from './JobView';

interface RemoveNodeWizardProps {
  nodeId: number;
  overview: CascadeOverview;
  onClose: () => void;
}

export default function RemoveNodeWizard({ nodeId, overview, onClose }: RemoveNodeWizardProps) {
  const { t } = useTranslation();
  const { planRemove, remove } = useCascadeActions();
  const { data: accesses = [] } = useSshAccesses();
  const { data: job } = useCascadeJob();
  const methods = useForm<RemoveNodeRequest>({
    defaultValues: { nodeId, uninstall: false, sshAccessId: 0 },
  });
  const request = useWatch({ control: methods.control }) as RemoveNodeRequest;
  const [step, setStep] = useState(0);
  const [plan, setPlan] = useState<CascadePlan | null>(null);
  const [busy, setBusy] = useState(false);

  const node = overview.nodes.find((item) => item.id === request.nodeId);
  const connections = overview.inbounds.filter(
    (inbound) =>
      inbound.nodeId === request.nodeId || (node !== undefined && inbound.exit === node.name),
  );

  const matchingAccess = () =>
    accesses.find(
      (access) =>
        access.host === node?.address ||
        Object.keys(access.knownHosts ?? {}).some((key) => key.startsWith(`${node?.address}:`)),
    )?.id ?? 0;

  const steps = [
    t('pages.cascade.wizard.node'),
    t('pages.cascade.wizard.server'),
    t('pages.cascade.wizard.check'),
    t('pages.cascade.wizard.removal'),
  ];

  const complete = [
    RemoveNodeFormSchema.shape.nodeId.safeParse(request.nodeId).success,
    !request.uninstall || request.sshAccessId > 0,
    plan !== null && plan.blockers.length === 0,
    false,
  ];

  const loadPlan = async () => {
    setStep(2);
    setPlan(null);
    setBusy(true);
    setPlan(await planRemove(methods.getValues()));
    setBusy(false);
  };

  const start = async () => {
    setBusy(true);
    const started = await remove(methods.getValues());
    setBusy(false);
    if (started) setStep(3);
  };

  const next = () => {
    if (step === 1) return loadPlan();
    if (step === 2) return start();
    if (request.sshAccessId === 0) methods.setValue('sshAccessId', matchingAccess());
    setStep(step + 1);
    return undefined;
  };

  const footer =
    step === 3 ? (
      <>
        <Button disabled={job?.status !== 'failed'} onClick={() => setStep(1)}>
          {t('pages.cascade.wizard.back')}
        </Button>
        <Button type="primary" onClick={onClose}>
          {t('pages.cascade.wizard.close')}
        </Button>
      </>
    ) : (
      <>
        <Button disabled={step === 0 || busy} onClick={() => setStep(step - 1)}>
          {t('pages.cascade.wizard.back')}
        </Button>
        <Button
          type="primary"
          danger={step === 2}
          disabled={!complete[step]}
          loading={busy}
          onClick={next}
        >
          {step === 2 ? t('pages.cascade.removeNode') : t('pages.cascade.wizard.next')}
        </Button>
      </>
    );

  return (
    <WizardFrame
      open
      title={t('pages.cascade.removeNode')}
      steps={steps}
      current={step}
      footer={footer}
      onClose={onClose}
    >
      <FormProvider {...methods}>
        <Form layout="vertical">
          {step === 0 && (
            <>
              <FormField
                name="nodeId"
                label={t('pages.cascade.wizard.node')}
                required
                onAfterChange={() => methods.setValue('sshAccessId', 0)}
              >
                <Select
                  aria-label={t('pages.cascade.wizard.node')}
                  options={overview.nodes.map((item) => ({
                    value: item.id,
                    label: `${item.name} · ${t(`pages.cascade.role.${item.role}`)} · ${item.address}`,
                  }))}
                />
              </FormField>
              <Form.Item label={t('pages.cascade.fields.connections')}>
                {connections.map((inbound) => (
                  <div key={inbound.id} className="cascade-route">
                    <span className="cascade-route-name">{inbound.remark}</span>
                    <span className="cascade-hop">
                      {overview.nodes.find((item) => item.id === inbound.nodeId)?.name}
                    </span>
                    <span className="cascade-hop">{inbound.port}</span>
                  </div>
                ))}
              </Form.Item>
            </>
          )}

          {step === 1 && (
            <>
              <FormField name="uninstall" valueProp="checked">
                <Checkbox>{t('pages.cascade.fields.uninstall')}</Checkbox>
              </FormField>
              {request.uninstall && (
                <SshAccessField defaults={{ name: node?.name, host: node?.address }} />
              )}
            </>
          )}
        </Form>
      </FormProvider>

      {step === 2 && <PlanView plan={plan} loading={busy && !plan} />}

      {step === 3 && job && <JobView job={job} />}
    </WizardFrame>
  );
}

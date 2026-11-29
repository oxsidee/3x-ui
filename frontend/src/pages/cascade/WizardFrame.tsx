import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Modal, Steps } from 'antd';

interface WizardFrameProps {
  open: boolean;
  title: string;
  steps: string[];
  current: number;
  footer: ReactNode;
  children: ReactNode;
  onClose: () => void;
}

function twoDigits(value: number): string {
  return String(value).padStart(2, '0');
}

export default function WizardFrame({
  open,
  title,
  steps,
  current,
  footer,
  children,
  onClose,
}: WizardFrameProps) {
  const { t } = useTranslation();
  return (
    <Modal
      open={open}
      title={title}
      footer={null}
      onCancel={onClose}
      width={760}
      mask={{ closable: false }}
      destroyOnHidden
    >
      <div className="cascade-wizard-head">
        <span
          className="cascade-wizard-number"
          aria-label={t('pages.cascade.wizard.step', { current: current + 1, total: steps.length })}
        >
          {twoDigits(current + 1)}
          <small> / {twoDigits(steps.length)}</small>
        </span>
        <h2 className="cascade-wizard-title">{steps[current]}</h2>
      </div>
      <Steps
        className="cascade-wizard-steps"
        size="small"
        current={current}
        responsive={false}
        items={steps.map((step) => ({ title: '', 'aria-label': step }))}
      />
      <div className="cascade-wizard-body">{children}</div>
      <div className="cascade-wizard-footer">{footer}</div>
    </Modal>
  );
}

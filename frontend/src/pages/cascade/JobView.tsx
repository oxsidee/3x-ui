import { useTranslation } from 'react-i18next';
import { Alert, Collapse, Steps } from 'antd';
import { LoadingOutlined } from '@ant-design/icons';

import type { CascadeJob } from '@/schemas/cascade';
import { NoteAlerts } from './PlanView';

const STEP_STATUS = {
  pending: 'wait',
  running: 'process',
  done: 'finish',
  failed: 'error',
} as const;

export default function JobView({ job }: { job: CascadeJob }) {
  const { t } = useTranslation();
  return (
    <>
      {job.status === 'success' && (
        <Alert type="success" showIcon title={t('pages.cascade.job.success')} />
      )}
      {job.status === 'failed' && (
        <Alert
          type="error"
          showIcon
          title={t('pages.cascade.job.failed')}
          description={job.error}
        />
      )}
      <Steps
        orientation="vertical"
        size="small"
        style={{ margin: '14px 0' }}
        items={job.steps.map((step) => ({
          title: t(`pages.cascade.steps.${step.key}`),
          status: STEP_STATUS[step.status],
          icon: step.status === 'running' ? <LoadingOutlined aria-hidden /> : undefined,
        }))}
      />
      <NoteAlerts notes={job.warnings} type="warning" />
      <Collapse
        size="small"
        items={[
          {
            key: 'log',
            label: t('pages.cascade.job.log'),
            children: <pre className="cascade-log">{job.log.join('\n')}</pre>,
          },
        ]}
      />
    </>
  );
}

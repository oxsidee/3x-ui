import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Button,
  Card,
  ConfigProvider,
  Layout,
  Modal,
  Result,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
  message,
} from 'antd';
import type { TableColumnsType } from 'antd';
import {
  CheckCircleOutlined,
  CloseCircleOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  ToolOutlined,
  WarningOutlined,
} from '@ant-design/icons';

import { useTheme } from '@/hooks/useTheme';
import { useCascadeActions, useCascadeJob, useCascadeOverview } from '@/api/queries/useCascade';
import type { CascadeNode, CascadeOverview } from '@/schemas/cascade';
import AppSidebar from '@/layouts/AppSidebar';
import PageHeading from '@/themes/iscreation/PageHeading';
import { setMessageInstance } from '@/utils/messageBus';
import AddNodeWizard from './AddNodeWizard';
import RemoveNodeWizard from './RemoveNodeWizard';
import EditNodeWizard from './EditNodeWizard';
import JobView from './JobView';
import { noteText } from './PlanView';
import './CascadePage.css';

interface Route {
  key: string;
  remark: string;
  exit: string;
  fronted: boolean;
  bridges: CascadeNode[];
}

function routesOf(overview: CascadeOverview): Route[] {
  const routes = new Map<string, Route>();
  for (const inbound of overview.inbounds) {
    if (inbound.role !== 'routed' || !inbound.enable) continue;
    const key = `${inbound.exit} ${inbound.remark} ${inbound.fronted}`;
    const route = routes.get(key) ?? {
      key,
      remark: inbound.remark,
      exit: inbound.exit,
      fronted: inbound.fronted,
      bridges: [],
    };
    const bridge = overview.nodes.find((node) => node.id === inbound.nodeId);
    if (bridge && !route.bridges.includes(bridge)) route.bridges.push(bridge);
    routes.set(key, route);
  }
  return [...routes.values()];
}

function Hop({ node, exit }: { node: CascadeNode | undefined; exit?: boolean }) {
  if (!node) return null;
  const down = !node.enable || node.status === 'offline';
  return (
    <span className={`cascade-hop ${exit ? 'is-exit' : ''}`}>
      <span className={`cascade-dot ${down ? 'is-down' : ''}`} />
      {node.name}
    </span>
  );
}

export default function CascadePage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [modal, modalContextHolder] = Modal.useModal();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const { data: overview, isPending, isFetching, error, refetch } = useCascadeOverview();
  const { data: job } = useCascadeJob();
  const { fix } = useCascadeActions();
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<number | null>(null);
  const [editing, setEditing] = useState<number | null>(null);
  const [fixing, setFixing] = useState(false);
  const [jobOpen, setJobOpen] = useState(false);

  const routes = useMemo(() => (overview ? routesOf(overview) : []), [overview]);
  const running = job?.status === 'running';
  const fixable = overview?.problems.some((problem) => problem.fixable) ?? false;

  const applyFix = () =>
    modal.confirm({
      title: t('pages.cascade.fixConfirm'),
      okText: t('pages.cascade.fix'),
      cancelText: t('cancel'),
      onOk: async () => {
        setFixing(true);
        if (await fix()) messageApi.success(t('pages.cascade.fixed'));
        setFixing(false);
      },
    });

  const columns: TableColumnsType<CascadeNode> = [
    {
      title: t('pages.cascade.columns.name'),
      render: (_, node) => <Hop node={node} exit={node.role === 'exit'} />,
    },
    {
      title: t('pages.cascade.columns.role'),
      render: (_, node) => (
        <Tag color={node.role === 'bridge' ? 'blue' : node.role === 'exit' ? 'red' : undefined}>
          {t(`pages.cascade.role.${node.role}`)}
        </Tag>
      ),
    },
    { title: t('pages.cascade.columns.address'), dataIndex: 'address' },
    {
      title: t('pages.cascade.columns.links'),
      render: (_, node) => {
        if (node.error) {
          return <Typography.Text type="danger">{t('pages.cascade.unavailable')}</Typography.Text>;
        }
        if (node.exits.length > 0) return `→ ${node.exits.join(', ')}`;
        if (node.bridges.length > 0) return `← ${node.bridges.join(', ')}`;
        return '—';
      },
    },
    {
      key: 'actions',
      align: 'right',
      render: (_, node) => (
        <Space size={4}>
          <Button
            type="text"
            icon={<EditOutlined aria-hidden />}
            aria-label={`${t('pages.cascade.editNode')} ${node.name}`}
            disabled={running}
            onClick={() => setEditing(node.id)}
          />
          <Button
            type="text"
            danger
            icon={<DeleteOutlined aria-hidden />}
            aria-label={`${t('pages.cascade.removeNode')} ${node.name}`}
            disabled={running}
            onClick={() => setRemoving(node.id)}
          />
        </Space>
      ),
    },
  ];

  const pageClass = ['nodes-page', 'cascade-page', isDark && 'is-dark', isUltra && 'is-ultra']
    .filter(Boolean)
    .join(' ');

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      {modalContextHolder}
      <Layout className={pageClass}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <PageHeading />
            {error ? (
              <Result
                status="error"
                title={t('somethingWentWrong')}
                subTitle={error.message}
                extra={<Button onClick={() => refetch()}>{t('refresh')}</Button>}
              />
            ) : (
              <Spin aria-live="off" spinning={isPending} size="large">
                {!overview ? (
                  <div className="loading-spacer" />
                ) : (
                  <div className="cascade-stack">
                    {job && (
                      <Card size="small">
                        <Space wrap>
                          <Tag
                            color={
                              running
                                ? 'processing'
                                : job.status === 'success'
                                  ? 'success'
                                  : 'error'
                            }
                          >
                            {t(`pages.cascade.job.${job.status}`)}
                          </Tag>
                          <span>{t(`pages.cascade.job.${job.kind}`, { node: job.node })}</span>
                          <Button size="small" onClick={() => setJobOpen(true)}>
                            {t('pages.cascade.job.open')}
                          </Button>
                        </Space>
                      </Card>
                    )}

                    <Card
                      size="small"
                      title={t('pages.cascade.nodes')}
                      extra={
                        <Space>
                          <Button
                            icon={<ReloadOutlined aria-hidden />}
                            aria-label={t('refresh')}
                            loading={isFetching}
                            onClick={() => refetch()}
                          />
                          <Button
                            type="primary"
                            icon={<PlusOutlined aria-hidden />}
                            disabled={running}
                            onClick={() => setAdding(true)}
                          >
                            {t('pages.cascade.addNode')}
                          </Button>
                        </Space>
                      }
                    >
                      <Table
                        rowKey="id"
                        size="small"
                        columns={columns}
                        dataSource={overview.nodes}
                        pagination={false}
                        scroll={{ x: 'max-content' }}
                      />
                    </Card>

                    <Card size="small" title={t('pages.cascade.scheme')}>
                      {routes.length === 0 && (
                        <Typography.Text type="secondary">
                          {t('pages.cascade.noConnections')}
                        </Typography.Text>
                      )}
                      {routes.map((route) => (
                        <div key={route.key} className="cascade-route">
                          <span className="cascade-route-name">{route.remark}</span>
                          {route.fronted && <Tag>CDN</Tag>}
                          {route.bridges.map((bridge) => (
                            <Hop key={bridge.id} node={bridge} />
                          ))}
                          <span className="cascade-arrow">→</span>
                          <Hop node={overview.nodes.find((n) => n.name === route.exit)} exit />
                        </div>
                      ))}
                    </Card>

                    <Card
                      size="small"
                      title={t('pages.cascade.checks')}
                      extra={
                        fixable && (
                          <Button
                            icon={<ToolOutlined aria-hidden />}
                            loading={fixing}
                            disabled={running}
                            onClick={applyFix}
                          >
                            {t('pages.cascade.fix')}
                          </Button>
                        )
                      }
                    >
                      {overview.problems.length === 0 && (
                        <div className="cascade-problem">
                          <CheckCircleOutlined
                            aria-hidden
                            style={{ color: 'var(--ant-color-success)' }}
                          />
                          {t('pages.cascade.noProblems')}
                        </div>
                      )}
                      {overview.problems.map((problem, index) => (
                        <div key={`${problem.code}-${index}`} className="cascade-problem">
                          {problem.severity === 'error' ? (
                            <CloseCircleOutlined
                              aria-hidden
                              style={{ color: 'var(--ant-color-error)' }}
                            />
                          ) : (
                            <WarningOutlined
                              aria-hidden
                              style={{ color: 'var(--ant-color-warning)' }}
                            />
                          )}
                          <span>{noteText(t, 'problems', problem)}</span>
                          {problem.fixable && <Tag>{t('pages.cascade.fixableTag')}</Tag>}
                        </div>
                      ))}
                    </Card>
                  </div>
                )}
              </Spin>
            )}
          </Layout.Content>
        </Layout>
      </Layout>
      {overview && (
        <AddNodeWizard open={adding} overview={overview} onClose={() => setAdding(false)} />
      )}
      {editing !== null && <EditNodeWizard nodeId={editing} onClose={() => setEditing(null)} />}
      {overview && removing !== null && (
        <RemoveNodeWizard nodeId={removing} overview={overview} onClose={() => setRemoving(null)} />
      )}
      <Modal
        open={jobOpen}
        title={job ? t(`pages.cascade.job.${job.kind}`, { node: job.node }) : ''}
        footer={null}
        onCancel={() => setJobOpen(false)}
        width={760}
      >
        {job && <JobView job={job} />}
      </Modal>
    </ConfigProvider>
  );
}

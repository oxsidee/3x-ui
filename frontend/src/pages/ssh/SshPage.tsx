import { useEffect, useState } from 'react';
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
  Tooltip,
  message,
} from 'antd';
import type { TableColumnsType } from 'antd';
import {
  ApiOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  UndoOutlined,
} from '@ant-design/icons';

import { useTheme } from '@/hooks/useTheme';
import { useCascadeActions, useSshAccesses } from '@/api/queries/useCascade';
import type { SshAccess } from '@/schemas/cascade';
import AppSidebar from '@/layouts/AppSidebar';
import PageHeading from '@/themes/iscreation/PageHeading';
import { setMessageInstance } from '@/utils/messageBus';
import SshAccessModal from './SshAccessModal';

export default function SshPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [modal, modalContextHolder] = Modal.useModal();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const { data = [], isPending, error, refetch } = useSshAccesses();
  const { deleteSsh, forgetSshHosts, checkSsh } = useCascadeActions();
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<SshAccess | null>(null);
  const [checking, setChecking] = useState<number | null>(null);

  const openForm = (access: SshAccess | null) => {
    setEditing(access);
    setFormOpen(true);
  };

  const check = async (access: SshAccess) => {
    setChecking(access.id);
    const answer = await checkSsh(access.id, access.host);
    setChecking(null);
    if (answer !== null) {
      modal.success({ title: access.name, content: answer });
    }
  };

  const columns: TableColumnsType<SshAccess> = [
    { title: t('pages.sshAccess.name'), dataIndex: 'name' },
    {
      title: t('pages.sshAccess.server'),
      render: (_, row) => (row.host ? `${row.host}:${row.port}` : '—'),
    },
    { title: t('pages.sshAccess.username'), dataIndex: 'username' },
    {
      title: t('pages.sshAccess.authType'),
      render: (_, row) => (
        <Tag>
          {row.authType === 'key' ? t('pages.sshAccess.privateKey') : t('pages.sshAccess.password')}
        </Tag>
      ),
    },
    {
      key: 'actions',
      align: 'right',
      render: (_, row) => (
        <Space size={4}>
          <Tooltip title={t('pages.sshAccess.check')}>
            <Button
              type="text"
              icon={<ApiOutlined aria-hidden />}
              aria-label={t('pages.sshAccess.check')}
              disabled={!row.host}
              loading={checking === row.id}
              onClick={() => check(row)}
            />
          </Tooltip>
          <Tooltip title={t('pages.sshAccess.forgetHosts')}>
            <Button
              type="text"
              icon={<UndoOutlined aria-hidden />}
              aria-label={t('pages.sshAccess.forgetHosts')}
              disabled={Object.keys(row.knownHosts ?? {}).length === 0}
              onClick={() => forgetSshHosts(row.id)}
            />
          </Tooltip>
          <Tooltip title={t('edit')}>
            <Button
              type="text"
              icon={<EditOutlined aria-hidden />}
              aria-label={t('edit')}
              onClick={() => openForm(row)}
            />
          </Tooltip>
          <Tooltip title={t('delete')}>
            <Button
              type="text"
              danger
              icon={<DeleteOutlined aria-hidden />}
              aria-label={t('delete')}
              onClick={() =>
                modal.confirm({
                  title: t('pages.sshAccess.deleteConfirm', { name: row.name }),
                  okText: t('delete'),
                  okType: 'danger',
                  cancelText: t('cancel'),
                  onOk: () => deleteSsh(row.id),
                })
              }
            />
          </Tooltip>
        </Space>
      ),
    },
  ];

  const pageClass = ['nodes-page', 'ssh-page', isDark && 'is-dark', isUltra && 'is-ultra']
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
              <Spin aria-live="off" spinning={isPending}>
                <Card
                  size="small"
                  title={t('menu.sshAccess')}
                  extra={
                    <Button
                      type="primary"
                      icon={<PlusOutlined aria-hidden />}
                      onClick={() => openForm(null)}
                    >
                      {t('pages.sshAccess.add')}
                    </Button>
                  }
                >
                  <Table
                    rowKey="id"
                    size="small"
                    columns={columns}
                    dataSource={data}
                    pagination={false}
                    scroll={{ x: 'max-content' }}
                  />
                </Card>
              </Spin>
            )}
          </Layout.Content>
        </Layout>
      </Layout>
      <SshAccessModal open={formOpen} access={editing} onClose={() => setFormOpen(false)} />
    </ConfigProvider>
  );
}

import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Spin,
  Typography,
} from 'antd';
import { PlusOutlined } from '@ant-design/icons';
import { z } from 'zod';

import { keys } from '@/api/queryKeys';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { CdnOriginConfigSchema, CdnOriginViewSchema } from '@/generated/zod';
import { HttpUtil } from '@/utils';

type Config = z.infer<typeof CdnOriginConfigSchema>;
type View = z.infer<typeof CdnOriginViewSchema>;

function originPath(nodeId: number) {
  return `/panel/api/cdn-origin/nodes/${nodeId}`;
}

function CdnOriginForm({ nodeId, address, view }: { nodeId: number; address: string; view: View }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<Config>();
  const port = Form.useWatch('port', form);
  const rules = Form.useWatch('rules', form);
  const save = useMutation({
    mutationFn: async (config: Config) => {
      const response = await HttpUtil.post(originPath(nodeId), config, {
        headers: { 'Content-Type': 'application/json' },
        silent: true,
      });
      if (!response.success) throw new Error(response.msg);
      return CdnOriginViewSchema.parse(response.obj);
    },
    onSuccess: (saved) => {
      queryClient.setQueryData(keys.settings.cdnOrigin(nodeId), saved);
      form.setFieldsValue({ ...saved.config, port: saved.config.port || 8088 });
    },
  });

  const host = address.includes(':') ? `[${address}]` : address;
  const options = view.inbounds.map((inbound) => ({
    value: inbound.tag,
    label: `${inbound.remark} · ${inbound.path}`,
  }));

  return (
    <Form<Config>
      form={form}
      layout="vertical"
      initialValues={{ ...view.config, port: view.config.port || 8088 }}
      onFinish={(config) => save.mutate(config)}
    >
      <Form.Item
        name="port"
        label={t('pages.settings.cdnOrigin.port')}
        rules={[{ required: true }]}
      >
        <InputNumber min={1} max={65535} precision={0} />
      </Form.Item>
      {host && port && !!rules?.length && (
        <Typography.Paragraph copyable>
          {t('pages.settings.cdnOrigin.source', { address: `http://${host}:${port}` })}
        </Typography.Paragraph>
      )}
      {view.config.rules.length > 0 && !view.running && (
        <Alert type="warning" showIcon title={t('pages.settings.cdnOrigin.stopped')} />
      )}
      {save.error && (
        <Alert type="error" showIcon title={save.error.message || t('somethingWentWrong')} />
      )}
      {save.isSuccess && (
        <Alert type="success" showIcon title={t('pages.settings.cdnOrigin.saved')} />
      )}
      <Form.List name="rules">
        {(fields, { add, remove }) => (
          <Space orientation="vertical" style={{ width: '100%' }}>
            {fields.map(({ key, name }) => (
              <Card size="small" key={key}>
                <Form.Item
                  name={[name, 'host']}
                  label={t('pages.settings.cdnOrigin.host')}
                  rules={[{ required: true, whitespace: true }]}
                >
                  <Input placeholder="cdn.example.com" />
                </Form.Item>
                <Form.Item
                  name={[name, 'inboundTag']}
                  label={t('pages.settings.cdnOrigin.inbound')}
                  rules={[{ required: true }]}
                >
                  <Select options={options} />
                </Form.Item>
                <Form.Item
                  name={[name, 'websiteUrl']}
                  label={t('pages.settings.cdnOrigin.website')}
                  rules={[{ required: true, type: 'url' }]}
                >
                  <Input placeholder="https://website.example.com" />
                </Form.Item>
                <Button danger onClick={() => remove(name)}>
                  {t('delete')}
                </Button>
              </Card>
            ))}
            <Button
              icon={<PlusOutlined aria-hidden />}
              onClick={() => add()}
              disabled={options.length === 0 || fields.length >= 32}
            >
              {t('add')}
            </Button>
            <Button type="primary" htmlType="submit" loading={save.isPending}>
              {t('pages.settings.save')}
            </Button>
          </Space>
        )}
      </Form.List>
    </Form>
  );
}

export default function CdnOriginTab() {
  const { t } = useTranslation();
  const { nodes } = useNodesQuery();
  const [nodeId, setNodeId] = useState<number>();
  const selected = nodes.find((node) => node.id === nodeId && node.enable && !node.transitive);
  const query = useQuery({
    queryKey: keys.settings.cdnOrigin(selected?.id),
    enabled: selected !== undefined,
    queryFn: async () => {
      if (!selected) throw new Error(t('pages.settings.cdnOrigin.node'));
      const response = await HttpUtil.get(originPath(selected.id), undefined, { silent: true });
      if (!response.success) throw new Error(response.msg);
      return CdnOriginViewSchema.parse(response.obj);
    },
    retry: false,
  });

  return (
    <Space orientation="vertical" style={{ width: '100%' }}>
      <Form layout="vertical">
        <Form.Item label={t('pages.settings.cdnOrigin.node')}>
          <Select
            aria-label={t('pages.settings.cdnOrigin.node')}
            value={selected?.id}
            onChange={setNodeId}
            options={nodes
              .filter((node) => node.enable && !node.transitive)
              .map((node) => ({
                value: node.id,
                label: node.name ?? node.address,
              }))}
          />
        </Form.Item>
      </Form>
      {query.isLoading && <Spin />}
      {query.error && (
        <Alert type="error" showIcon title={query.error.message || t('somethingWentWrong')} />
      )}
      {selected && query.data && (
        <CdnOriginForm
          key={selected.id}
          nodeId={selected.id}
          address={selected.address ?? ''}
          view={query.data}
        />
      )}
    </Space>
  );
}

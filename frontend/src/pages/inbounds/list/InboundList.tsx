import { useCallback, useMemo, useRef, useState, type Key } from 'react';
import { useLocation, useSearchParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import {
  Button,
  Card,
  Checkbox,
  Dropdown,
  Input,
  Modal,
  Popconfirm,
  Popover,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  type MenuProps,
} from 'antd';
import {
  PlusOutlined,
  MenuOutlined,
  MoreOutlined,
  ExportOutlined,
  ImportOutlined,
  ReloadOutlined,
  InfoCircleOutlined,
  DeleteOutlined,
  SearchOutlined,
  FolderOpenOutlined,
  EditOutlined,
  EyeOutlined,
} from '@ant-design/icons';

import { HttpUtil, RandomUtil } from '@/utils';
import { usePointerRowReorder } from '@/hooks/usePointerRowReorder';
import { activateOnKey } from '@/utils/a11y';

import { buildRowActionsMenu } from './RowActions';
import { useInboundColumns } from './useInboundColumns';
import { buildHostRemarksByInboundId, formatHostRemarksLabel } from './helpers';
import InboundStatsModal from './InboundStatsModal';
import InboundOrderHandle from './InboundOrderHandle';
import {
  assignInbounds,
  moveItem,
  reorderInboundLayout,
  service,
  ungrouped,
  useInboundLayout,
  type InboundGroup,
} from './useInboundLayout';
import type { DBInboundRecord, GeneralAction, InboundListProps, RowAction } from './types';
import './InboundList.css';

const hiddenGroupsKey = 'x-ui.inbound-hidden-groups';

function readHiddenGroups(): Set<string> {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(hiddenGroupsKey) ?? 'null');
    if (Array.isArray(stored)) {
      return new Set(stored.filter((id): id is string => typeof id === 'string'));
    }
  } catch {
    return new Set([service]);
  }
  return new Set([service]);
}

function HostRemarksSuffix({ remarks }: { remarks: string[] }) {
  if (remarks.length === 0) return null;
  const { display, full } = formatHostRemarksLabel(remarks);
  return (
    <Tooltip title={full}>
      <span className="inbound-host-remarks"> ({display})</span>
    </Tooltip>
  );
}

export default function InboundList({
  dbInbounds,
  clientCount,
  lastOnlineMap: _lastOnlineMap,
  inboundSpeed,
  expireDiff,
  trafficDiff,
  pageSize,
  isMobile,
  subEnable,
  nodesById,
  hasActiveNode,
  hosts,
  onAddInbound,
  onGeneralAction,
  onRowAction,
  onBulkDelete,
}: InboundListProps) {
  const { t } = useTranslation();
  const [statsRecord, setStatsRecord] = useState<DBInboundRecord | null>(null);
  const [selectedRowKeys, setSelectedRowKeys] = useState<number[]>([]);
  // Node filter (#4997): 'all' shows everything, 0 is the local-panel
  // sentinel (inbounds without a nodeId), otherwise a node id. Session-only.
  const [nodeFilter, setNodeFilter] = useState<number | 'all'>('all');
  const [groupFilter, setGroupFilter] = useState('all');
  const [hiddenGroups, setHiddenGroups] = useState(readHiddenGroups);
  const [editGroup, setEditGroup] = useState<{ id?: string; name: string } | null>(null);
  const { layout, saving, pendingGroups, save } = useInboundLayout();
  const listRef = useRef<HTMLDivElement>(null);
  const ordering = !!layout;
  const location = useLocation();
  const [searchParams] = useSearchParams();
  const searchParam = searchParams.get('search');
  const [searchKey, setSearchKey] = useState(() => searchParam || '');
  const [prevLocationKey, setPrevLocationKey] = useState(location.key);

  if (location.key !== prevLocationKey) {
    setPrevLocationKey(location.key);
    if (searchParam !== null) {
      setSearchKey(searchParam);
    }
  }

  const showNodeFilter = useMemo(
    () => nodesById.size > 0 || dbInbounds.some((ib) => ib.nodeId != null),
    [nodesById, dbInbounds],
  );

  const nodeFilterOptions = useMemo(
    () => [
      { value: 'all' as const, label: t('pages.clients.filters.nodes') },
      { value: 0, label: t('pages.clients.filters.localPanel') },
      ...Array.from(nodesById.values()).map((n) => ({ value: n.id, label: n.name || `#${n.id}` })),
    ],
    [nodesById, t],
  );

  const hostRemarksByInboundId = useMemo(() => buildHostRemarksByInboundId(hosts), [hosts]);

  const visibleInbounds = useMemo(() => {
    let list = dbInbounds;
    if (nodeFilter === 0) list = list.filter((ib) => ib.nodeId == null);
    else if (nodeFilter !== 'all') list = list.filter((ib) => ib.nodeId === nodeFilter);
    const q = searchKey.trim().toLowerCase();
    if (!q) return list;
    return list.filter((ib) => {
      if ((ib.remark || '').toLowerCase().includes(q)) return true;
      if (String(ib.port).includes(q)) return true;
      if ((ib.protocol || '').toLowerCase().includes(q)) return true;
      const hostRemarks = hostRemarksByInboundId.get(ib.id) ?? [];
      return hostRemarks.some((remark) => remark.toLowerCase().includes(q));
    });
  }, [dbInbounds, nodeFilter, searchKey, hostRemarksByInboundId]);

  const onSwitchEnable = useCallback(async (dbInbound: DBInboundRecord, next: boolean) => {
    const previous = dbInbound.enable;
    dbInbound.enable = next;
    try {
      const formData = new FormData();
      formData.append('enable', String(next));
      const msg = await HttpUtil.post(`/panel/api/inbounds/setEnable/${dbInbound.id}`, formData);
      if (!msg?.success) dbInbound.enable = previous;
    } catch {
      dbInbound.enable = previous;
    }
  }, []);

  const hasAnyRemark = useMemo(
    () =>
      dbInbounds.some((i) => typeof i.remark === 'string' && i.remark.trim() !== '') ||
      dbInbounds.some((i) => (hostRemarksByInboundId.get(i.id)?.length ?? 0) > 0),
    [dbInbounds, hostRemarksByInboundId],
  );

  const hasAnySubSortIndex = useMemo(
    () => !layout?.revision && dbInbounds.some((i) => (i.subSortIndex ?? 1) !== 1),
    [dbInbounds, layout?.revision],
  );

  const groups = useMemo(() => {
    const stored = layout?.groups ?? [{ id: ungrouped, name: '', inboundIds: [] }];
    const currentIds = new Set(dbInbounds.map((inbound) => inbound.id));
    const assigned = new Set(stored.flatMap((group) => group.inboundIds));
    const remaining = dbInbounds
      .filter((inbound) => !assigned.has(inbound.id))
      .sort((a, b) => a.subSortIndex - b.subSortIndex || a.id - b.id)
      .map((inbound) => inbound.id);
    return stored.map((group) => {
      const inboundIds = group.inboundIds.filter((id) => currentIds.has(id));
      if (group.id === ungrouped) inboundIds.push(...remaining);
      return { ...group, inboundIds };
    });
  }, [dbInbounds, layout]);

  const groupName = (group: InboundGroup) =>
    group.id === ungrouped
      ? t('pages.inbounds.layout.ungrouped')
      : group.id === service
        ? t('pages.inbounds.layout.service')
        : group.name;

  const groupOptions = groups.map((group) => ({ value: group.id, label: groupName(group) }));
  const { drag, onPointerDown } = usePointerRowReorder<number | string>({
    containerRef: listRef,
    disabled: !ordering || saving,
    preview: true,
    rowSelector: (from) =>
      typeof from === 'number' ? '[data-order-inbound]' : '[data-order-group]',
    getRowKey: (target, from) => {
      if (typeof from === 'string') return target.dataset.orderGroup ?? null;
      const owner = groups.find((group) => group.inboundIds.includes(from));
      return owner?.id === target.dataset.orderParent ? Number(target.dataset.orderInbound) : null;
    },
    isNoop: (drop) => reorderInboundLayout(groups, drop) === groups,
    onDrop: (drop) => save(reorderInboundLayout(groups, drop)),
  });
  const orderedGroups =
    drag?.to != null
      ? reorderInboundLayout(groups, { ...drag, to: drag.to })
      : (pendingGroups ?? groups);
  const visibleById = new Map(visibleInbounds.map((inbound) => [inbound.id, inbound]));
  const displayedGroups = orderedGroups.filter(
    (group) => !hiddenGroups.has(group.id) && (groupFilter === 'all' || group.id === groupFilter),
  );
  const displayedIDs = displayedGroups.flatMap((group) =>
    group.inboundIds.filter((id) => visibleById.has(id)),
  );

  const setGroupVisible = (id: string, shown: boolean) => {
    const updated = new Set(hiddenGroups);
    if (shown) updated.delete(id);
    else updated.add(id);
    setHiddenGroups(updated);
    if (!shown && groupFilter === id) setGroupFilter('all');
    setSelectedRowKeys([]);
    try {
      localStorage.setItem(hiddenGroupsKey, JSON.stringify([...updated]));
    } catch {
      return;
    }
  };

  const toggleSelect = useCallback((id: number, checked: boolean) => {
    setSelectedRowKeys((prev) => {
      const next = new Set(prev);
      if (checked) next.add(id);
      else next.delete(id);
      return Array.from(next);
    });
  }, []);

  const selectAll = (checked: boolean) => setSelectedRowKeys(checked ? displayedIDs : []);

  const allSelected =
    displayedIDs.length > 0 && displayedIDs.every((id) => selectedRowKeys.includes(id));
  const someSelected = !allSelected && displayedIDs.some((id) => selectedRowKeys.includes(id));

  const handleBulkDelete = useCallback(async () => {
    const ok = await onBulkDelete(selectedRowKeys);
    if (ok) setSelectedRowKeys([]);
  }, [onBulkDelete, selectedRowKeys]);

  const columns = useInboundColumns({
    hasAnyRemark,
    hasAnySubSortIndex,
    hasActiveNode,
    nodesById,
    hostRemarksByInboundId,
    clientCount,
    inboundSpeed,
    subEnable,
    expireDiff,
    trafficDiff,
    onRowAction,
    onSwitchEnable,
  });

  const tableScrollX = useMemo(
    () => columns.reduce((sum, c) => sum + (typeof c.width === 'number' ? c.width : 0), 0),
    [columns],
  );

  const paginationFor = (rows: DBInboundRecord[]) => {
    if (ordering) return false as const;
    const size = pageSize > 0 ? pageSize : rows.length || 1;
    return { pageSize: size, showSizeChanger: false, hideOnSinglePage: true };
  };

  const groupIndex = (id: string) => groups.findIndex((group) => group.id === id);
  const moveGroup = (from: string, to: number) => {
    const next = moveItem(groups, groupIndex(from), to);
    if (next !== groups) save(next);
  };

  const moveInbound = (group: InboundGroup, id: number, to: number) => {
    const next = moveItem(group.inboundIds, group.inboundIds.indexOf(id), to);
    if (next !== group.inboundIds) {
      save(groups.map((item) => (item.id === group.id ? { ...item, inboundIds: next } : item)));
    }
  };

  const removeGroup = (group: InboundGroup) => {
    const updated = assignInbounds(groups, ungrouped, group.inboundIds).filter(
      (item) => item.id !== group.id,
    );
    save(updated, () => {
      if (groupFilter === group.id) setGroupFilter('all');
    });
  };

  const moveMenu = (ids: number[], exclude?: string) => ({
    items: groupOptions
      .filter((option) => option.value !== exclude)
      .map((option) => ({
        key: option.value,
        label: option.label,
      })),
    onClick: ({ key }: { key: string }) => {
      save(assignInbounds(groups, key, ids));
      setSelectedRowKeys([]);
    },
  });

  const rowControls = (group: InboundGroup, record: DBInboundRecord) => (
    <Space size={2}>
      {ordering && (
        <InboundOrderHandle
          label={t('pages.inbounds.layout.move')}
          disabled={saving}
          onPointerDown={(event) => onPointerDown(record.id, event)}
          onStep={(offset) =>
            moveInbound(group, record.id, group.inboundIds.indexOf(record.id) + offset)
          }
        />
      )}
      {!!layout && (
        <Dropdown trigger={['click']} menu={moveMenu([record.id], group.id)} disabled={saving}>
          <Button
            type="text"
            size="small"
            icon={<FolderOpenOutlined aria-hidden />}
            aria-label={t('pages.inbounds.layout.assign')}
          />
        </Dropdown>
      )}
    </Space>
  );

  const inboundTarget = (group: InboundGroup, id: number) => ({
    'data-order-inbound': id,
    'data-order-parent': group.id,
    className: drag?.from === id ? 'inbound-layout-dragging' : '',
  });

  const generalActionsMenu: MenuProps = {
    items: [
      {
        key: 'import',
        icon: <ImportOutlined aria-hidden />,
        label: t('pages.inbounds.importInbound'),
      },
      { key: 'export', icon: <ExportOutlined aria-hidden />, label: t('pages.inbounds.export') },
      ...(subEnable
        ? [
            {
              key: 'subs',
              icon: <ExportOutlined aria-hidden />,
              label: `${t('pages.inbounds.export')} — ${t('pages.settings.subSettings')}`,
            },
          ]
        : []),
      {
        key: 'resetInbounds',
        icon: <ReloadOutlined aria-hidden />,
        label: t('pages.inbounds.resetAllTraffic'),
      },
    ],
    onClick: ({ key }) => onGeneralAction(key as GeneralAction),
  };

  const renderRows = (rows: DBInboundRecord[], group: InboundGroup) =>
    isMobile ? (
      <div className="inbound-cards">
        {rows.length === 0 ? (
          <div className="card-empty">
            <ImportOutlined aria-hidden style={{ fontSize: 28, opacity: 0.5 }} />
            <div>{t('noData')}</div>
          </div>
        ) : (
          <>
            {rows.map((record) => (
              <div
                key={record.id}
                {...inboundTarget(group, record.id)}
                className={`inbound-card${selectedRowKeys.includes(record.id) ? ' is-selected' : ''}${drag?.from === record.id ? ' inbound-layout-dragging' : ''}`}
              >
                <div className="card-head">
                  <Checkbox
                    checked={selectedRowKeys.includes(record.id)}
                    onChange={(e) => toggleSelect(record.id, e.target.checked)}
                  />
                  <span className="card-id">#{record.id}</span>
                  <span className="tag-name">
                    <span className="inbound-remark">{record.remark}</span>
                    <HostRemarksSuffix remarks={hostRemarksByInboundId.get(record.id) ?? []} />
                  </span>
                  <div className="card-actions">
                    {rowControls(group, record)}
                    <Tooltip title={t('pages.inbounds.inboundInfo')}>
                      <InfoCircleOutlined
                        className="row-action-trigger"
                        role="button"
                        tabIndex={0}
                        aria-label={t('pages.inbounds.inboundInfo')}
                        onClick={() => setStatsRecord(record)}
                        onKeyDown={activateOnKey(() => setStatsRecord(record))}
                      />
                    </Tooltip>
                    <Switch
                      aria-label={t('pages.inbounds.enable')}
                      checked={record.enable}
                      size="small"
                      onChange={(next) => onSwitchEnable(record, next)}
                    />
                    <Dropdown
                      trigger={['click']}
                      placement="bottomRight"
                      menu={{
                        items: buildRowActionsMenu({
                          record,
                          subEnable,
                          t,
                          isMobile: true,
                          hasClients: (clientCount[record.id]?.clients || 0) > 0,
                        }),
                        onClick: ({ key }) =>
                          onRowAction({ key: key as RowAction, dbInbound: record }),
                      }}
                    >
                      <Button
                        type="text"
                        size="small"
                        className="row-action-trigger"
                        icon={<MoreOutlined aria-hidden />}
                        aria-label={t('more')}
                      />
                    </Dropdown>
                  </div>
                </div>
              </div>
            ))}
          </>
        )}
      </div>
    ) : (
      <Table
        columns={[
          ...(layout
            ? [
                {
                  key: 'layout',
                  width: ordering ? 72 : 40,
                  render: (_: unknown, record: DBInboundRecord) => rowControls(group, record),
                },
              ]
            : []),
          ...columns.map((column) => (ordering ? { ...column, sorter: undefined } : column)),
        ]}
        onRow={(record) => inboundTarget(group, record.id)}
        dataSource={rows}
        rowKey={(r) => r.id}
        rowSelection={{
          selectedRowKeys,
          onChange: (keys: Key[]) =>
            setSelectedRowKeys((current) => [
              ...current.filter((id) => !rows.some((row) => row.id === id)),
              ...keys.filter(
                (key): key is number =>
                  typeof key === 'number' && rows.some((row) => row.id === key),
              ),
            ]),
        }}
        pagination={paginationFor(rows)}
        scroll={{ x: tableScrollX + (ordering ? 72 : 40) }}
        style={{ marginTop: 10 }}
        size="small"
        locale={{
          emptyText: (
            <div className="card-empty">
              <ImportOutlined aria-hidden style={{ fontSize: 32, marginBottom: 8 }} />
              <div>{t('noData')}</div>
            </div>
          ),
        }}
      />
    );

  return (
    <Card
      hoverable
      title={
        <Space wrap>
          <Button
            type="primary"
            onClick={onAddInbound}
            icon={<PlusOutlined aria-hidden />}
            aria-label={t('pages.inbounds.addInbound')}
          >
            {!isMobile && t('pages.inbounds.addInbound')}
          </Button>
          <Dropdown trigger={['click']} menu={generalActionsMenu}>
            <Button
              type="primary"
              icon={<MenuOutlined aria-hidden />}
              aria-label={t('pages.inbounds.generalActions')}
            >
              {!isMobile && t('pages.inbounds.generalActions')}
            </Button>
          </Dropdown>
          {showNodeFilter && (
            <Select
              value={nodeFilter}
              onChange={(v) => setNodeFilter(v)}
              options={nodeFilterOptions}
              showSearch
              popupMatchSelectWidth={false}
              style={{ minWidth: isMobile ? 90 : 140 }}
              aria-label={t('pages.clients.filters.nodes')}
            />
          )}
          <Input
            value={searchKey}
            onChange={(e) => setSearchKey(e.target.value)}
            placeholder={t('search')}
            allowClear
            prefix={<SearchOutlined aria-hidden />}
            style={{ maxWidth: isMobile ? 110 : 200 }}
            aria-label={t('search')}
          />
          {layout && (
            <>
              <Select
                value={groupFilter}
                aria-label={t('pages.inbounds.layout.groups')}
                onChange={(value) => {
                  setGroupFilter(value);
                  setSelectedRowKeys([]);
                }}
                options={[
                  { value: 'all', label: t('pages.inbounds.layout.groups') },
                  ...groupOptions.filter(({ value }) => !hiddenGroups.has(value)),
                ]}
              />
              <Popover
                trigger="click"
                placement="bottomLeft"
                content={
                  <Space orientation="vertical" className="inbound-layout-visibility">
                    {groupOptions.map(({ value, label }) => (
                      <Checkbox
                        key={value}
                        checked={!hiddenGroups.has(value)}
                        onChange={(event) => setGroupVisible(value, event.target.checked)}
                      >
                        {label}
                      </Checkbox>
                    ))}
                  </Space>
                }
              >
                <Button icon={<EyeOutlined aria-hidden />}>
                  {t('pages.inbounds.layout.visibility')}
                </Button>
              </Popover>
              <Button
                icon={<PlusOutlined aria-hidden />}
                disabled={saving}
                onClick={() => setEditGroup({ name: '' })}
              >
                {t('pages.inbounds.layout.create')}
              </Button>
            </>
          )}
          {selectedRowKeys.length > 0 && (
            <>
              {layout && (
                <Dropdown trigger={['click']} menu={moveMenu(selectedRowKeys)} disabled={saving}>
                  <Button icon={<FolderOpenOutlined aria-hidden />}>
                    {t('pages.inbounds.layout.assign')}
                  </Button>
                </Dropdown>
              )}
              <Tag
                color="blue"
                closable
                onClose={() => setSelectedRowKeys([])}
                style={{ marginInlineEnd: 0 }}
              >
                {t('pages.inbounds.selectedCount', { count: selectedRowKeys.length })}
              </Tag>
              <Button
                danger
                icon={<DeleteOutlined aria-hidden />}
                onClick={handleBulkDelete}
                aria-label={t('delete')}
              >
                {!isMobile && t('delete')}
              </Button>
            </>
          )}
        </Space>
      }
    >
      <Space orientation="vertical" className="inbound-layout" ref={listRef}>
        {isMobile && displayedIDs.length > 0 && (
          <div className="card-bulk-bar">
            <Checkbox
              checked={allSelected}
              indeterminate={someSelected}
              onChange={(e) => selectAll(e.target.checked)}
            >
              {t('pages.inbounds.selectAll')}
            </Checkbox>
            {selectedRowKeys.length > 0 && (
              <span className="bulk-count">{selectedRowKeys.length}</span>
            )}
          </div>
        )}
        {displayedGroups.map((group) => {
          const rows = group.inboundIds.flatMap((id) => {
            const row = visibleById.get(id);
            return row ? [row] : [];
          });
          return (
            <section
              key={group.id}
              className={`inbound-layout-group${drag?.from === group.id ? ' inbound-layout-dragging' : ''}`}
              data-order-group={group.id}
            >
              {(groups.length > 2 || group.id !== ungrouped || ordering) && (
                <div className="inbound-layout-heading">
                  {ordering && (
                    <InboundOrderHandle
                      label={t('pages.inbounds.layout.moveGroup')}
                      disabled={saving}
                      onPointerDown={(event) => onPointerDown(group.id, event)}
                      onStep={(offset) => moveGroup(group.id, groupIndex(group.id) + offset)}
                    />
                  )}
                  <strong>{groupName(group)}</strong>
                  {group.id !== ungrouped && group.id !== service && (
                    <>
                      <Button
                        type="text"
                        size="small"
                        icon={<EditOutlined aria-hidden />}
                        aria-label={t('pages.inbounds.layout.edit')}
                        onClick={() => setEditGroup({ id: group.id, name: group.name })}
                      />
                      <Popconfirm
                        title={t('pages.inbounds.layout.delete')}
                        description={t('pages.inbounds.layout.deleteHelp')}
                        okText={t('delete')}
                        okButtonProps={{ danger: true }}
                        onConfirm={() => removeGroup(group)}
                      >
                        <Button
                          type="text"
                          size="small"
                          danger
                          disabled={saving}
                          icon={<DeleteOutlined aria-hidden />}
                          aria-label={t('pages.inbounds.layout.delete')}
                        />
                      </Popconfirm>
                    </>
                  )}
                </div>
              )}
              {renderRows(rows, group)}
            </section>
          );
        })}
      </Space>

      <Modal
        open={editGroup !== null}
        title={t(editGroup?.id ? 'pages.inbounds.layout.edit' : 'pages.inbounds.layout.create')}
        onCancel={() => setEditGroup(null)}
        okButtonProps={{ disabled: !editGroup?.name.trim() || saving }}
        onOk={() => {
          if (!editGroup?.name.trim()) return;
          const name = editGroup.name.trim();
          save(
            editGroup.id
              ? groups.map((group) => (group.id === editGroup.id ? { ...group, name } : group))
              : [
                  ...groups,
                  { id: RandomUtil.randomSeq(24, { type: 'hex' }), name, inboundIds: [] },
                ],
            () => {
              if (!editGroup.id) setGroupFilter('all');
              setEditGroup(null);
            },
          );
        }}
      >
        <Input
          autoFocus
          maxLength={80}
          aria-label={t('pages.inbounds.layout.name')}
          placeholder={t('pages.inbounds.layout.name')}
          value={editGroup?.name ?? ''}
          onChange={(event) =>
            setEditGroup((current) => current && { ...current, name: event.target.value })
          }
        />
      </Modal>

      <InboundStatsModal
        open={isMobile && !!statsRecord}
        record={statsRecord}
        hasActiveNode={hasActiveNode}
        nodesById={nodesById}
        clientCount={clientCount}
        inboundSpeed={inboundSpeed}
        trafficDiff={trafficDiff}
        expireDiff={expireDiff}
        onClose={() => setStatsRecord(null)}
      />
    </Card>
  );
}

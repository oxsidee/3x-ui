import '@testing-library/jest-dom/vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

import InboundList from '@/pages/inbounds/list/InboundList';
import type { DBInboundRecord } from '@/pages/inbounds/list/types';
import type { InboundLayout } from '@/pages/inbounds/list/useInboundLayout';

import { installPointerEvents, pointAt } from './pointer-events';
import { renderWithProviders } from './test-utils';

it('previews drag order and saves only committed layout changes', async () => {
  vi.restoreAllMocks();
  installPointerEvents();
  localStorage.removeItem('x-ui.inbound-hidden-groups');
  const layout: InboundLayout = {
    revision: 1,
    groups: [
      { id: 'public', name: 'Public', inboundIds: [1, 2] },
      { id: 'ungrouped', name: '', inboundIds: [3] },
      { id: 'service', name: '', inboundIds: [4] },
    ],
  };
  let saved = layout;
  const updates: InboundLayout[] = [];
  const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async (url, init) => {
    if (String(url) === '/csrf-token') return Response.json({ success: true, obj: 'test-csrf' });
    if (String(url) !== '/panel/api/inbounds/layout')
      return Response.json({ success: true, obj: {} });
    if (init?.method !== 'POST') return Response.json({ success: true, obj: saved });
    if (!new Headers(init.headers).get('Content-Type')?.startsWith('application/json')) {
      return Response.json({ success: false, msg: 'request body failed validation' });
    }
    const submitted = JSON.parse(String(init.body)) as InboundLayout;
    updates.push(submitted);
    saved = { ...submitted, revision: submitted.revision + 1 };
    return Response.json({ success: true, obj: saved });
  });
  const rows: DBInboundRecord[] = ['Spain', 'Switzerland', 'Netherlands', 'Internal relay'].map(
    (remark, index) => ({
      id: index + 1,
      enable: true,
      port: 11000 + index,
      remark,
      protocol: 'vless',
      subSortIndex: 1,
      up: 0,
      down: 0,
      total: 0,
      expiryTime: 0,
      _expiryTime: null,
      settings: {},
      streamSettings: {},
    }),
  );
  try {
    const { container } = renderWithProviders(
      <MemoryRouter>
        <InboundList
          dbInbounds={rows}
          clientCount={{}}
          onlineClients={[]}
          lastOnlineMap={{}}
          inboundSpeed={{}}
          expireDiff={0}
          trafficDiff={0}
          pageSize={10}
          isMobile={false}
          subEnable
          nodesById={new Map()}
          hasActiveNode={false}
          hosts={[]}
          onAddInbound={vi.fn()}
          onGeneralAction={vi.fn()}
          onRowAction={vi.fn()}
          onBulkDelete={vi.fn(async () => true)}
        />
      </MemoryRouter>,
    );
    const toggleGroup = async (name: string) => {
      const button = await screen.findByRole('button', { name: 'Group visibility' });
      if (!screen.queryByRole('checkbox', { name })) fireEvent.click(button);
      fireEvent.click(await screen.findByRole('checkbox', { name }));
      fireEvent.click(button);
    };
    await screen.findByRole('button', { name: 'Group visibility' });
    expect(screen.queryByText('Internal relay')).not.toBeInTheDocument();
    await toggleGroup('Service');
    expect(screen.getByText('Internal relay')).toBeVisible();
    await toggleGroup('Public');
    expect(screen.queryByText('Spain')).not.toBeInTheDocument();
    await toggleGroup('Public');
    expect(screen.getByText('Spain')).toBeVisible();
    expect(updates).toEqual([]);

    const find = (selector: string) => {
      const target = container.querySelector<HTMLElement>(selector);
      if (!target) throw new Error('Missing drag target ' + selector);
      return target;
    };
    const drag = (source: HTMLElement, target: HTMLElement) => {
      pointAt(target);
      fireEvent.pointerDown(source, { button: 0, pointerId: 1, clientY: 0 });
      fireEvent.pointerMove(document, { pointerId: 1, clientX: 10, clientY: 32 });
    };
    const drop = (source: HTMLElement) => {
      pointAt(source);
      fireEvent.pointerUp(document, { pointerId: 1, clientX: 10, clientY: 32 });
    };

    const dragSecondRow = () =>
      drag(
        within(find('[data-order-inbound="2"]')).getByRole('button', { name: /^Move inbound/ }),
        find('[data-order-inbound="1"]'),
      );
    dragSecondRow();
    expect(find('[data-order-inbound="2"]').nextElementSibling).toBe(
      find('[data-order-inbound="1"]'),
    );
    expect(updates).toEqual([]);
    fireEvent.pointerCancel(document, { pointerId: 1 });
    expect(find('[data-order-inbound="1"]').nextElementSibling).toBe(
      find('[data-order-inbound="2"]'),
    );
    expect(updates).toEqual([]);
    dragSecondRow();
    drop(find('[data-order-inbound="2"]'));
    await waitFor(() =>
      expect(updates[0]).toEqual({
        ...layout,
        groups: [{ ...layout.groups[0], inboundIds: [2, 1] }, ...layout.groups.slice(1)],
      }),
    );
    await waitFor(() =>
      expect(find('[data-order-inbound="2"]').nextElementSibling).toBe(
        find('[data-order-inbound="1"]'),
      ),
    );
    drag(
      within(find('[data-order-group="service"]')).getByRole('button', { name: /^Move group/ }),
      find('[data-order-group="public"]'),
    );
    expect(
      [...container.querySelectorAll<HTMLElement>('[data-order-group]')].map(
        (group) => group.dataset.orderGroup,
      ),
    ).toEqual(['service', 'public', 'ungrouped']);
    expect(updates).toHaveLength(1);
    drop(find('[data-order-group="service"]'));
    await waitFor(() =>
      expect(updates[1]).toEqual({
        revision: 2,
        groups: [layout.groups[2], { ...layout.groups[0], inboundIds: [2, 1] }, layout.groups[1]],
      }),
    );
    await waitFor(() => {
      const move = within(find('[data-order-inbound="1"]')).getByRole('button', {
        name: 'Move to group',
      });
      expect(move).toBeEnabled();
    });
    fireEvent.click(
      within(find('[data-order-inbound="1"]')).getByRole('button', { name: 'Move to group' }),
    );
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Service' }));
    await waitFor(() =>
      expect(updates[2]).toEqual({
        revision: 3,
        groups: [
          { ...layout.groups[2], inboundIds: [4, 1] },
          { ...layout.groups[0], inboundIds: [2] },
          layout.groups[1],
        ],
      }),
    );
    await waitFor(() =>
      expect(find('[data-order-inbound="1"]')).toHaveAttribute('data-order-parent', 'service'),
    );
    await toggleGroup('Service');
    expect(screen.queryByText('Spain')).not.toBeInTheDocument();

    const addGroup = screen.getByRole('button', { name: 'Add group' });
    await waitFor(() => expect(addGroup).toBeEnabled());
    fireEvent.click(addGroup);
    fireEvent.change(await screen.findByRole('textbox', { name: 'Group name' }), {
      target: { value: 'New group' },
    });
    const dialog = screen.getByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'OK' }));
    expect(await within(container).findByText('New group', { selector: 'strong' })).toBeVisible();
    expect(updates[3].groups.at(-1)).toMatchObject({ name: 'New group', inboundIds: [] });

    const removeGroup = within(find('[data-order-group="public"]')).getByRole('button', {
      name: 'Delete group',
    });
    await waitFor(() => expect(removeGroup).toBeEnabled());
    fireEvent.click(removeGroup);
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }));
    await waitFor(() =>
      expect(find('[data-order-inbound="2"]')).toHaveAttribute('data-order-parent', 'ungrouped'),
    );
    expect(container.querySelector('[data-order-group="public"]')).not.toBeInTheDocument();
    expect(updates[4].groups).toEqual([
      { ...layout.groups[2], inboundIds: [4, 1] },
      { ...layout.groups[1], inboundIds: [3, 2] },
      updates[3].groups.at(-1),
    ]);
  } finally {
    fetchMock.mockRestore();
    vi.unstubAllGlobals();
    localStorage.removeItem('x-ui.inbound-hidden-groups');
  }
}, 20000);

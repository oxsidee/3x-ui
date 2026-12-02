import '@testing-library/jest-dom/vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

import InboundList from '@/pages/inbounds/list/InboundList';
import type { DBInboundRecord } from '@/pages/inbounds/list/types';
import type { InboundLayout } from '@/pages/inbounds/list/useInboundLayout';
import { HttpUtil, Msg } from '@/utils';

import { renderWithProviders } from './test-utils';

it('saves group and inbound drag order and hides service rows until selected', async () => {
  const layout: InboundLayout = {
    revision: 1,
    groups: [
      { id: 'public', name: 'Public', inboundIds: [1, 2] },
      { id: 'ungrouped', name: '', inboundIds: [3] },
      { id: 'service', name: '', inboundIds: [4] },
    ],
  };
  const get = vi.spyOn(HttpUtil, 'get').mockResolvedValue(new Msg(true, '', layout));
  const post = vi.spyOn(HttpUtil, 'post').mockImplementation(async (url, data) => {
    if (url !== '/panel/api/inbounds/layout') return new Msg(true, '', {});
    const submitted = data as InboundLayout;
    return new Msg(true, '', { ...submitted, revision: submitted.revision + 1 });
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
    const serviceFilter = await screen.findByRole('checkbox', { name: 'Include service inbounds' });
    expect(screen.queryByText('Internal relay')).not.toBeInTheDocument();
    fireEvent.click(serviceFilter);
    expect(screen.getByText('Internal relay')).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Subscription order' }));

    const find = (selector: string) => {
      const target = container.querySelector<HTMLElement>(selector);
      if (!target) throw new Error('Missing drag target ' + selector);
      return target;
    };
    const drag = (source: HTMLElement, target: HTMLElement) => {
      const values = new Map<string, string>();
      const dataTransfer = {
        setData: (key: string, value: string) => values.set(key, value),
        getData: (key: string) => values.get(key) ?? '',
        get types() {
          return [...values.keys()];
        },
      };
      fireEvent.dragStart(source, { dataTransfer });
      fireEvent.dragOver(target, { dataTransfer });
      fireEvent.drop(target, { dataTransfer });
    };

    drag(
      within(find('[data-order-inbound="2"]')).getByRole('button', { name: /^Move inbound/ }),
      find('[data-order-inbound="1"]'),
    );
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/panel/api/inbounds/layout', {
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
    await waitFor(() =>
      expect(post).toHaveBeenLastCalledWith('/panel/api/inbounds/layout', {
        revision: 2,
        groups: [layout.groups[2], { ...layout.groups[0], inboundIds: [2, 1] }, layout.groups[1]],
      }),
    );
  } finally {
    get.mockRestore();
    post.mockRestore();
  }
}, 20000);

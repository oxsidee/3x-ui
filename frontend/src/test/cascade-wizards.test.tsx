import { describe, it, expect, vi } from 'vitest';
import { act, fireEvent, screen } from '@testing-library/react';

import AddNodeWizard from '@/pages/cascade/AddNodeWizard';
import RemoveNodeWizard from '@/pages/cascade/RemoveNodeWizard';
import type { CascadeOverview } from '@/schemas/cascade';
import { renderWithProviders } from './test-utils';

const actions = vi.hoisted(() => ({
  planAdd: vi.fn(async () => ({ node: 'RU-2', actions: [], warnings: [], blockers: [] })),
  add: vi.fn(async () => true),
  planRemove: vi.fn(async () => ({
    node: 'RU-1',
    actions: [],
    warnings: [],
    blockers: [{ code: 'mainOutbound', params: { outbound: 'inner-nl', node: 'RU-1' } }],
  })),
  remove: vi.fn(async () => true),
}));

vi.mock('@/api/queries/useCascade', () => ({
  useCascadeActions: () => actions,
  useCascadeJob: () => ({ data: null }),
  useSshAccesses: () => ({
    data: [
      {
        id: 5,
        name: 'ru2',
        host: '203.0.113.20',
        port: 22,
        username: 'root',
        authType: 'password',
      },
      {
        id: 8,
        name: 'jump-ru1',
        host: '198.51.100.11',
        port: 22,
        username: 'operator',
        authType: 'key',
      },
    ],
  }),
}));

const overview: CascadeOverview = {
  nodes: [
    {
      id: 2,
      name: 'RU-1',
      address: '198.51.100.11',
      role: 'bridge',
      status: 'online',
      enable: true,
      outboundTag: '',
      error: '',
      exits: ['SP-1'],
      bridges: [],
    },
  ],
  inbounds: [
    {
      id: 7,
      nodeId: 2,
      remark: 'Spain',
      port: 10002,
      role: 'routed',
      exit: 'SP-1',
      fronted: false,
      enable: true,
      clients: 3,
    },
  ],
  problems: [],
};

function button(name: RegExp): HTMLButtonElement {
  return screen.getByRole('button', { name }) as HTMLButtonElement;
}

function pick(label: RegExp, option: RegExp) {
  const select = screen.getByRole('combobox', { name: label });
  fireEvent.mouseDown(select);
  const popup = document
    .getElementById(select.getAttribute('aria-controls') ?? '')
    ?.closest('.ant-select-dropdown');
  const item = Array.from(popup?.querySelectorAll('.ant-select-item-option') ?? []).find((node) =>
    option.test(node.textContent ?? ''),
  );
  if (!item) throw new Error(`option ${option} not found`);
  fireEvent.click(item);
}

describe('cascade wizards', () => {
  it(
    'sends the SSH jump host in both the plan and the installation request',
    { timeout: 10_000 },
    async () => {
      renderWithProviders(<AddNodeWizard open overview={overview} onClose={() => {}} />);

      fireEvent.click(screen.getByRole('radio', { name: /^Bridge/ }));
      fireEvent.click(button(/Next$/));
      expect(button(/Next$/).disabled).toBe(true);
      pick(/Copy node/, /RU-1/);
      expect(button(/Next$/).disabled).toBe(false);
      fireEvent.click(button(/Next$/));

      fireEvent.change(screen.getByRole('textbox', { name: /Node name/ }), {
        target: { value: 'RU-2' },
      });
      pick(/^SSH access$/, /ru2/);
      pick(/SSH jump host/, /jump-ru1/);
      expect(button(/Next$/).disabled).toBe(false);
      await act(async () => {
        fireEvent.click(button(/Next$/));
      });

      expect(actions.planAdd).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ sshJumpAccessId: 8 }),
      );
      expect(button(/Start$/).disabled).toBe(false);
      await act(async () => {
        fireEvent.click(button(/Start$/));
      });
      expect(actions.add).toHaveBeenCalledTimes(1);
      expect(actions.add).toHaveBeenCalledWith(
        expect.objectContaining({
          role: 'bridge',
          templateNodeId: 2,
          name: 'RU-2',
          sshAccessId: 5,
          sshJumpAccessId: 8,
          address: '203.0.113.20',
          panelPort: 2053,
        }),
      );
    },
  );

  it('does not let a blocked removal start', async () => {
    renderWithProviders(<RemoveNodeWizard nodeId={2} overview={overview} onClose={() => {}} />);

    fireEvent.click(button(/Next$/));
    await act(async () => {
      fireEvent.click(button(/Next$/));
    });
    expect(screen.getByText(/inner-nl/)).toBeTruthy();

    const confirm = button(/Remove node$/);
    expect(confirm.disabled).toBe(true);
    fireEvent.click(confirm);
    expect(actions.remove).not.toHaveBeenCalled();
  });
});

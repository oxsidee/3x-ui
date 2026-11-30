import { describe, expect, it } from 'vitest';

import {
  buildEditRequest,
  initialEditValues,
  needsServerAccess,
} from '@/pages/cascade/editRequest';
import type { CascadeEditForm } from '@/schemas/cascade';

const form: CascadeEditForm = {
  nodeId: 3,
  name: 'SP-1',
  address: '203.0.113.5',
  panelPort: 2053,
  role: 'exit',
  connections: [
    {
      key: 'Spain|false',
      name: 'Spain',
      port: 10002,
      sni: 'avito.ru',
      fronted: false,
      bridges: [],
    },
    { key: 'Spain CDN|true', name: 'Spain CDN', port: 8080, sni: '', fronted: true, bridges: [] },
  ],
  entrySni: 'zoom.us',
  peers: [
    { id: 1, name: 'RU-1', linked: true },
    { id: 4, name: 'RU-2', linked: false },
  ],
};

describe('cascade edit request', () => {
  it('sends nothing for values the user did not touch', () => {
    const request = buildEditRequest(form, initialEditValues(form));
    expect(request).toEqual({
      nodeId: 3,
      name: '',
      address: '',
      panelPort: 0,
      sshAccessId: 0,
      connections: [],
      entrySni: '',
      peerIds: null,
    });
    expect(needsServerAccess(request)).toBe(false);
  });

  it('sends only the changed fields, so untouched settings are not rewritten', () => {
    const values = initialEditValues(form);
    values.address = '203.0.113.9';
    values.connections[0].port = 10009;
    values.peerIds = [1, 4];
    const request = buildEditRequest(form, values);
    expect(request.connections).toEqual([{ key: 'Spain|false', name: '', port: 10009, sni: '' }]);
    expect(request.address).toBe('203.0.113.9');
    expect(request.peerIds).toEqual([1, 4]);
    expect(needsServerAccess(request)).toBe(true);
  });
});

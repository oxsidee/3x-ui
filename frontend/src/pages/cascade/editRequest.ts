import type { CascadeEditForm, EditNodeRequest, EditNodeValues } from '@/schemas/cascade';

export function initialEditValues(form: CascadeEditForm): EditNodeValues {
  return {
    name: form.name,
    address: form.address,
    panelPort: form.panelPort,
    sshAccessId: 0,
    connections: form.connections.map(({ key, name, port, sni }) => ({ key, name, port, sni })),
    entrySni: form.entrySni,
    peerIds: form.peers.filter((peer) => peer.linked).map((peer) => peer.id),
  };
}

function changed<T>(next: T, current: T, unchanged: T): T {
  return next === current ? unchanged : next;
}

export function buildEditRequest(form: CascadeEditForm, values: EditNodeValues): EditNodeRequest {
  const before = initialEditValues(form);
  const connections = values.connections.flatMap((connection, index) => {
    const original = before.connections[index];
    const next = {
      key: connection.key,
      name: changed(connection.name.trim(), original.name, ''),
      port: changed(connection.port, original.port, 0),
      sni: changed(connection.sni.trim(), original.sni, ''),
    };
    return next.name || next.port || next.sni ? [next] : [];
  });
  const samePeers =
    values.peerIds.length === before.peerIds.length &&
    values.peerIds.every((id) => before.peerIds.includes(id));
  return {
    nodeId: form.nodeId,
    name: changed(values.name.trim(), before.name, ''),
    address: changed(values.address.trim(), before.address, ''),
    panelPort: changed(values.panelPort, before.panelPort, 0),
    sshAccessId: values.sshAccessId,
    connections,
    entrySni: changed(values.entrySni.trim(), before.entrySni, ''),
    peerIds: samePeers ? null : values.peerIds,
  };
}

export function needsServerAccess(request: EditNodeRequest): boolean {
  return request.address !== '' || request.panelPort !== 0;
}

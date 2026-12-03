import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { z } from 'zod';

import { InboundLayoutSchema } from '@/generated/zod';
import type { PointerRowDrop } from '@/hooks/usePointerRowReorder';
import { HttpUtil } from '@/utils';

export type InboundLayout = z.infer<typeof InboundLayoutSchema>;
export type InboundGroup = InboundLayout['groups'][number];

export const ungrouped = 'ungrouped';
export const service = 'service';

const endpoint = '/panel/api/inbounds/layout';
const queryKey = ['inbounds', 'layout'] as const;

export function useInboundLayout() {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey,
    queryFn: async () => {
      const response = await HttpUtil.get(endpoint, undefined, { silent: true });
      if (!response?.success) throw new Error(response?.msg);
      return InboundLayoutSchema.parse(response.obj);
    },
  });
  const mutation = useMutation({
    mutationFn: async (layout: InboundLayout) => {
      const response = await HttpUtil.post(endpoint, layout, {
        headers: { 'Content-Type': 'application/json' },
      });
      if (!response?.success) throw new Error(response?.msg);
      return InboundLayoutSchema.parse(response.obj);
    },
    onSuccess: (layout) => queryClient.setQueryData(queryKey, layout),
    onError: () => void queryClient.invalidateQueries({ queryKey }),
  });
  return {
    layout: query.data,
    saving: mutation.isPending,
    pendingGroups: mutation.isPending ? mutation.variables?.groups : undefined,
    save: (groups: InboundGroup[], onSuccess?: () => void) => {
      if (query.data && !mutation.isPending)
        mutation.mutate({ ...query.data, groups }, { onSuccess });
    },
  };
}

export function moveItem<T>(items: T[], from: number, to: number): T[] {
  if (from < 0 || from >= items.length || to < 0 || to >= items.length || from === to) {
    return items;
  }
  const next = [...items];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
}

export function reorderInboundLayout(
  groups: InboundGroup[],
  { from, to, after }: PointerRowDrop<number | string>,
): InboundGroup[] {
  if (typeof from === 'string' && typeof to === 'string') {
    return moveItem(
      groups,
      groups.findIndex((group) => group.id === from),
      groups.findIndex((group) => group.id === to),
    );
  }
  if (typeof from !== 'number' || typeof to !== 'number' || from === to) return groups;
  const group = groups.find((item) => item.inboundIds.includes(from));
  if (!group) return groups;
  const source = group.inboundIds.indexOf(from);
  const target = group.inboundIds.indexOf(to);
  if (target < 0) return groups;
  const destination = target + Number(after) - Number(source < target);
  const inboundIds = moveItem(group.inboundIds, source, destination);
  return inboundIds === group.inboundIds
    ? groups
    : groups.map((item) => (item.id === group.id ? { ...item, inboundIds } : item));
}

export function assignInbounds(groups: InboundGroup[], groupId: string, ids: number[]) {
  const moving = new Set(ids);
  return groups.map((group) => {
    const remaining = group.inboundIds.filter((id) => !moving.has(id));
    if (group.id === groupId) remaining.push(...ids);
    return { ...group, inboundIds: remaining };
  });
}

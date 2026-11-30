import { useEffect, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';

import { HttpUtil, Msg } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';
import { keys } from '@/api/queryKeys';
import {
  CascadeEditFormSchema,
  CascadeJobSchema,
  CascadeOverviewSchema,
  CascadePlanSchema,
  SshAccessListSchema,
  type AddNodeRequest,
  type CascadePlan,
  type EditNodeRequest,
  type RemoveNodeRequest,
  type SshAccessInput,
} from '@/schemas/cascade';

const JSON_BODY = { headers: { 'Content-Type': 'application/json' } };

function unwrap<T>(msg: Msg<T>, fallback: string): T {
  if (!msg.success || msg.obj == null) throw new Error(msg.msg || fallback);
  return msg.obj;
}

export function useCascadeOverview() {
  return useQuery({
    queryKey: keys.cascade.overview(),
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/cascade/overview', undefined, { silent: true });
      return unwrap(parseMsg(msg, CascadeOverviewSchema, 'cascade/overview'), 'overview');
    },
  });
}

export function useCascadeJob() {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: keys.cascade.job(),
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/cascade/job', undefined, { silent: true });
      if (!msg.success) throw new Error(msg.msg || 'job');
      if (msg.obj == null) return null;
      return unwrap(parseMsg(msg, CascadeJobSchema, 'cascade/job'), 'job');
    },
    refetchInterval: (state) => (state.state.data?.status === 'running' ? 1500 : false),
    staleTime: 0,
  });

  const previous = useRef<string | undefined>(undefined);
  const status = query.data?.status;
  useEffect(() => {
    if (previous.current === 'running' && status && status !== 'running') {
      queryClient.invalidateQueries({ queryKey: keys.cascade.overview() });
      queryClient.invalidateQueries({ queryKey: keys.nodes.root() });
      queryClient.invalidateQueries({ queryKey: keys.inbounds.root() });
      queryClient.invalidateQueries({ queryKey: keys.subBalancers.root() });
      queryClient.invalidateQueries({ queryKey: keys.hosts.root() });
    }
    previous.current = status;
  }, [status, queryClient]);

  return query;
}

export function useCascadeEditForm(nodeId: number) {
  return useQuery({
    queryKey: keys.cascade.editForm(nodeId),
    queryFn: async () => {
      const msg = await HttpUtil.get(`/panel/api/cascade/editForm/${nodeId}`, undefined, {
        silent: true,
      });
      return unwrap(parseMsg(msg, CascadeEditFormSchema, 'cascade/editForm'), 'editForm');
    },
    staleTime: Infinity,
    gcTime: 0,
  });
}

export function useSshAccesses() {
  return useQuery({
    queryKey: keys.cascade.ssh(),
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/cascade/ssh/list', undefined, { silent: true });
      return unwrap(parseMsg(msg, SshAccessListSchema, 'cascade/ssh/list'), 'ssh');
    },
  });
}

export function useCascadeActions() {
  const queryClient = useQueryClient();
  const refreshJob = () => queryClient.invalidateQueries({ queryKey: keys.cascade.job() });
  const refreshSsh = () => queryClient.invalidateQueries({ queryKey: keys.cascade.ssh() });

  const plan = async (path: string, body: unknown): Promise<CascadePlan | null> => {
    const msg = await HttpUtil.post(path, body, JSON_BODY);
    if (!msg.success) return null;
    return parseMsg(msg, CascadePlanSchema, path).obj as CascadePlan;
  };

  const start = async (path: string, body: unknown) => {
    const msg = await HttpUtil.post(path, body, JSON_BODY);
    await refreshJob();
    return msg.success;
  };

  return {
    planAdd: (body: AddNodeRequest) => plan('/panel/api/cascade/planAdd', body),
    add: (body: AddNodeRequest) => start('/panel/api/cascade/add', body),
    planRemove: (body: RemoveNodeRequest) => plan('/panel/api/cascade/planRemove', body),
    planEdit: (body: EditNodeRequest) => plan('/panel/api/cascade/planEdit', body),
    edit: (body: EditNodeRequest) => start('/panel/api/cascade/edit', body),
    remove: (body: RemoveNodeRequest) => start('/panel/api/cascade/remove', body),
    fix: async () => {
      const msg = await HttpUtil.post('/panel/api/cascade/fix');
      await queryClient.invalidateQueries({ queryKey: keys.cascade.overview() });
      await queryClient.invalidateQueries({ queryKey: keys.subBalancers.root() });
      return msg.success;
    },
    saveSsh: async (id: number | null, body: SshAccessInput) => {
      const path = id ? `/panel/api/cascade/ssh/update/${id}` : '/panel/api/cascade/ssh/add';
      const msg = await HttpUtil.post<{ id: number }>(path, body, JSON_BODY);
      await refreshSsh();
      return msg.success ? (msg.obj?.id ?? null) : null;
    },
    deleteSsh: async (id: number) => {
      const msg = await HttpUtil.post(`/panel/api/cascade/ssh/del/${id}`);
      await refreshSsh();
      return msg.success;
    },
    forgetSshHosts: async (id: number) => {
      const msg = await HttpUtil.post(`/panel/api/cascade/ssh/forgetHosts/${id}`);
      await refreshSsh();
      return msg.success;
    },
    checkSsh: async (id: number, address: string) => {
      const msg = await HttpUtil.post<string>(
        `/panel/api/cascade/ssh/check/${id}`,
        { address },
        JSON_BODY,
      );
      await refreshSsh();
      return msg.success ? (msg.obj ?? '') : null;
    },
  };
}

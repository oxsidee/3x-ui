import { z } from 'zod';

const list = <T extends z.ZodType>(item: T) =>
  z
    .array(item)
    .nullish()
    .transform((value) => value ?? []);

export const SshAccessSchema = z.object({
  id: z.number(),
  name: z.string(),
  host: z.string(),
  port: z.number(),
  username: z.string(),
  authType: z.enum(['password', 'key']),
  knownHosts: z.record(z.string(), z.string()).nullish(),
});
export type SshAccess = z.infer<typeof SshAccessSchema>;
export const SshAccessListSchema = list(SshAccessSchema);

export const CascadeNoteSchema = z.object({
  code: z.string(),
  params: z.record(z.string(), z.string()).nullish(),
});
export type CascadeNote = z.infer<typeof CascadeNoteSchema>;

export const CascadePlanSchema = z.object({
  node: z.string(),
  actions: list(CascadeNoteSchema),
  warnings: list(CascadeNoteSchema),
  blockers: list(CascadeNoteSchema),
});
export type CascadePlan = z.infer<typeof CascadePlanSchema>;

export const CascadeRoleSchema = z.enum(['bridge', 'exit', 'standalone']);
export type CascadeRole = z.infer<typeof CascadeRoleSchema>;

export const CascadeNodeSchema = z.object({
  id: z.number(),
  name: z.string(),
  address: z.string(),
  role: CascadeRoleSchema,
  status: z.string(),
  enable: z.boolean(),
  outboundTag: z.string(),
  error: z.string(),
  exits: list(z.string()),
  bridges: list(z.string()),
});
export type CascadeNode = z.infer<typeof CascadeNodeSchema>;

export const CascadeInboundSchema = z.object({
  id: z.number(),
  nodeId: z.number(),
  remark: z.string(),
  port: z.number(),
  role: z.enum(['relay', 'routed', 'direct']),
  exit: z.string(),
  fronted: z.boolean(),
  enable: z.boolean(),
  clients: z.number(),
});
export type CascadeInbound = z.infer<typeof CascadeInboundSchema>;

export const CascadeProblemSchema = z.object({
  code: z.string(),
  severity: z.enum(['error', 'warning']),
  fixable: z.boolean(),
  params: z.record(z.string(), z.string()).nullish(),
});
export type CascadeProblem = z.infer<typeof CascadeProblemSchema>;

export const CascadeOverviewSchema = z.object({
  nodes: list(CascadeNodeSchema),
  inbounds: list(CascadeInboundSchema),
  problems: list(CascadeProblemSchema),
});
export type CascadeOverview = z.infer<typeof CascadeOverviewSchema>;

export const CascadeJobSchema = z.object({
  id: z.string(),
  kind: z.enum(['add', 'remove', 'edit']),
  node: z.string(),
  status: z.enum(['running', 'success', 'failed']),
  error: z.string(),
  steps: list(
    z.object({ key: z.string(), status: z.enum(['pending', 'running', 'done', 'failed']) }),
  ),
  warnings: list(CascadeNoteSchema),
  log: list(z.string()),
  startedAt: z.number(),
  finishedAt: z.number(),
});
export type CascadeJob = z.infer<typeof CascadeJobSchema>;

const filled = (key: string) => z.string().trim().min(1, key);

export const SshAccessFormSchema = z.object({
  name: filled('pages.sshAccess.required'),
  host: z.string().trim(),
  port: z
    .number({ error: 'pages.sshAccess.required' })
    .int()
    .min(1, 'pages.sshAccess.required')
    .max(65535, 'pages.sshAccess.required'),
  username: filled('pages.sshAccess.required'),
  authType: z.enum(['password', 'key']),
  secret: z.string(),
  passphrase: z.string(),
  sudoPassword: z.string().optional(),
  clearSudoPassword: z.boolean().optional(),
});
export type SshAccessInput = z.infer<typeof SshAccessFormSchema>;

export const AddNodeFormSchema = z.object({
  role: z.enum(['bridge', 'exit']),
  templateNodeId: z.number().int().positive('pages.cascade.fields.required'),
  name: filled('pages.cascade.fields.required'),
  connectionName: z.string().trim(),
  sshAccessId: z.number().int().positive('pages.cascade.fields.required'),
  sshJumpAccessId: z.number().int().positive().optional(),
  address: filled('pages.cascade.fields.required'),
  panelPort: z.number().int().min(1).max(65535),
  bridgeNodeIds: z.array(z.number()),
  extraInboundIds: z.array(z.number()),
});
export type AddNodeRequest = z.infer<typeof AddNodeFormSchema>;

export const RemoveNodeFormSchema = z.object({
  nodeId: z.number().int().positive('pages.cascade.fields.required'),
  uninstall: z.boolean(),
  sshAccessId: z.number().int(),
});
export type RemoveNodeRequest = z.infer<typeof RemoveNodeFormSchema>;

export const CascadeEditFormSchema = z.object({
  nodeId: z.number(),
  name: z.string(),
  address: z.string(),
  panelPort: z.number(),
  role: CascadeRoleSchema,
  connections: list(
    z.object({
      key: z.string(),
      name: z.string(),
      port: z.number(),
      sni: z.string(),
      fronted: z.boolean(),
      bridges: list(z.string()),
    }),
  ),
  entrySni: z.string(),
  peers: list(z.object({ id: z.number(), name: z.string(), linked: z.boolean() })),
});
export type CascadeEditForm = z.infer<typeof CascadeEditFormSchema>;

export const EditNodeFormSchema = z.object({
  name: filled('pages.cascade.fields.required'),
  address: filled('pages.cascade.fields.required'),
  panelPort: z.number().int().min(1).max(65535),
  sshAccessId: z.number().int(),
  connections: z.array(
    z.object({ key: z.string(), name: z.string(), port: z.number(), sni: z.string() }),
  ),
  entrySni: z.string(),
  peerIds: z.array(z.number()),
});
export type EditNodeValues = z.infer<typeof EditNodeFormSchema>;

export interface EditNodeRequest extends Omit<EditNodeValues, 'peerIds'> {
  nodeId: number;
  peerIds: number[] | null;
}

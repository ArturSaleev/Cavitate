import type { FormEvent } from 'react';

import {
  CheckCircle2,
  Info,
  KeyRound,
  LoaderCircle,
  Pause,
  Pencil,
  Play,
  Plus,
  Radio,
  Settings2,
  Square,
  Trash2,
} from 'lucide-react';

import { dictionaries } from '../i18n';
import type { CatalogItem, InstalledPackage } from '../market';
import {
  Dialog,
  DialogTrigger,
} from './ui/dialog';
import { InstalledMCPServers } from './InstalledMCPServers';
import { MCPServerDialog } from './MCPServerDialog';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';

type KeyValuePair = {
  key: string;
  value: string;
};

type ServerStatus = {
  id: number;
  name: string;
  transport: 'stdio' | 'http_stream' | string;
  launch_command: string;
  launch_command_display: string;
  command: string;
  args: string[];
  env_vars: KeyValuePair[];
  env_passthrough: string[];
  working_dir: string;
  url: string;
  bearer_token_env_var: string;
  headers: KeyValuePair[];
  header_env_vars: KeyValuePair[];
  auth_type: 'none' | 'oauth2' | string;
  oauth_provider: string;
  oauth_authorize_url: string;
  oauth_token_url: string;
  oauth_refresh_url: string;
  oauth_client_id: string;
  oauth_client_secret: string;
  oauth_scopes: string[];
  disabled_tool_names: string[];
  oauth_connected: boolean;
  oauth_connected_at: string;
  oauth_last_error: string;
  auto_start: boolean;
  status: 'Running' | 'Stopped' | 'Remote' | string;
  health_status: 'healthy' | 'failed' | 'unknown' | string;
  health_error: string;
  health_checked_at: string;
  is_enabled: boolean;
};

type ServerFormState = {
  name: string;
  transport: 'stdio' | 'http_stream';
  command: string;
  args: string[];
  env_vars: KeyValuePair[];
  env_passthrough: string[];
  working_dir: string;
  url: string;
  bearer_token_env_var: string;
  headers: KeyValuePair[];
  header_env_vars: KeyValuePair[];
  auth_type: 'none' | 'oauth2';
  oauth_provider: string;
  oauth_authorize_url: string;
  oauth_token_url: string;
  oauth_refresh_url: string;
  oauth_client_id: string;
  oauth_client_secret: string;
  oauth_scopes: string[];
  auto_start: boolean;
};

type ProjectServersPanelProps = {
  labels: typeof dictionaries.en.labels;
  messages: typeof dictionaries.en.messages;
  selectedProject: {
    project_id: number;
    name: string;
    root_path: string;
    servers: ServerStatus[];
    installed_integrations?: Array<{ catalog_item_id: string }>;
  };
  addServerOpen: boolean;
  setAddServerOpen: (open: boolean) => void;
  editingServerId: number | null;
  resetServerEditor: () => void;
  serverForm: ServerFormState;
  updateServerForm: <K extends keyof ServerFormState>(key: K, value: ServerFormState[K]) => void;
  editingServerIntegrationCatalogItemId: string | null;
  catalogItems: CatalogItem[];
  installedPackages: InstalledPackage[];
  addingCatalogItemId: string | null;
  onPerformCatalogInstall: (
    item: CatalogItem,
    projectId: number,
    config: Record<string, unknown>,
  ) => Promise<boolean>;
  onActionError: (message: string | null) => void;
  addingServer: boolean;
  addServer: (event: FormEvent<HTMLFormElement>) => void | Promise<void>;
  busyServerId: number | null;
  checkServerHealth: (serverId: number) => void | Promise<void>;
  runServerAction: (serverId: number, action: 'start' | 'stop') => void | Promise<void>;
  openAuthModal: (serverId: number) => void;
  openServerTools: (server: ServerStatus) => void | Promise<void>;
  serverToolsLoadingId: number | null;
  inspectServer: (server: ServerStatus) => void | Promise<void>;
  inspectingServerId: number | null;
  startEditServer: (server: ServerStatus) => void;
  setServerEnabled: (serverId: number, enabled: boolean) => void | Promise<void>;
  deleteServer: (serverId: number) => void | Promise<void>;
};

function statusTone(status: string) {
  return status === 'Running'
    ? 'bg-status-running/15 text-status-running border-status-running/30'
    : status === 'Disabled'
      ? 'bg-amber-500/10 text-amber-600 border-amber-500/30'
      : status === 'Remote'
        ? 'bg-brand-solid/12 text-electric-blue border-electric-blue/30'
        : 'bg-muted text-muted-foreground border-border';
}

function statusIcon(status: string) {
  return status === 'Running' ? (
    <Play className="h-3.5 w-3.5 fill-current" />
  ) : status === 'Disabled' ? (
    <Pause className="h-3.5 w-3.5" />
  ) : status === 'Remote' ? (
    <Radio className="h-3.5 w-3.5" />
  ) : (
    <Square className="h-3.5 w-3.5" />
  );
}

function healthTone(status: string) {
  return status === 'healthy'
    ? 'bg-status-running/15 text-status-running border-status-running/30'
    : status === 'failed'
      ? 'bg-destructive/10 text-destructive border-destructive/30'
      : 'bg-muted text-muted-foreground border-border';
}

function healthLabel(status: string, labels: typeof dictionaries.en.labels) {
  if (status === 'healthy') {
    return labels.healthy;
  }
  if (status === 'failed') {
    return labels.failed;
  }
  return labels.unknown;
}

export function ProjectServersPanel({
  labels,
  messages,
  selectedProject,
  addServerOpen,
  setAddServerOpen,
  editingServerId,
  resetServerEditor,
  serverForm,
  updateServerForm,
  editingServerIntegrationCatalogItemId,
  catalogItems,
  installedPackages,
  addingCatalogItemId,
  onPerformCatalogInstall,
  onActionError,
  addingServer,
  addServer,
  busyServerId,
  checkServerHealth,
  runServerAction,
  openAuthModal,
  openServerTools,
  serverToolsLoadingId,
  inspectServer,
  inspectingServerId,
  startEditServer,
  setServerEnabled,
  deleteServer,
}: ProjectServersPanelProps) {
  return (
    <section className="rounded-2xl border border-border bg-card p-6">
      <div className="mb-4 flex items-center justify-between gap-3">
        <h3 className="text-lg font-semibold">{labels.servers}</h3>
        <Dialog
          open={addServerOpen}
          onOpenChange={(open) => {
            setAddServerOpen(open);
            if (!open) {
              resetServerEditor();
            }
          }}
        >
          <DialogTrigger asChild>
            <button className="inline-flex h-10 items-center justify-center gap-2 whitespace-nowrap rounded-md bg-brand-solid px-4 text-sm font-medium text-white transition-colors hover:bg-brand-solid/90">
              <Plus className="h-4 w-4" />
              {labels.addServer}
            </button>
          </DialogTrigger>
          <MCPServerDialog labels={labels} messages={messages} serverForm={serverForm}
            updateServerForm={updateServerForm} editingServerId={editingServerId}
            editingServerIntegrationCatalogItemId={editingServerIntegrationCatalogItemId}
            addingServer={addingServer} addServer={addServer}
            installed={<InstalledMCPServers labels={labels} messages={messages} selectedProject={selectedProject}
              catalogItems={catalogItems} installedPackages={installedPackages} addingCatalogItemId={addingCatalogItemId}
              onPerformCatalogInstall={onPerformCatalogInstall} onActionError={onActionError}
              onClose={() => setAddServerOpen(false)} />}
          />
        </Dialog>
      </div>

      {selectedProject.servers.length === 0 ? (
        <div className="rounded-xl border border-dashed border-border bg-background px-4 py-8 text-center text-muted-foreground">
          {messages.noServers}
        </div>
      ) : (
        <div className="space-y-4">
          {selectedProject.servers.map((server) => {
            const busy = busyServerId === server.id;

            return (
              <div key={server.id} className="rounded-xl border border-border bg-background p-5">
                <div className="flex items-start justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <h4 className="font-semibold">{server.name}</h4>
                    <span className="rounded-full border border-border bg-muted px-2 py-1 text-xs text-muted-foreground">
                      {server.transport === 'http_stream' ? labels.httpStreaming : labels.stdio}
                    </span>
                  </div>

                  <div className="flex shrink-0 items-center gap-2">
                  {server.transport === 'stdio' ? (
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <button
                          aria-label={server.status === 'Running' ? labels.stop : labels.start}
                          onClick={() => void runServerAction(server.id, server.status === 'Running' ? 'stop' : 'start')}
                          disabled={busy || !server.is_enabled}
                          className={`inline-flex h-9 w-9 items-center justify-center rounded-md transition-colors disabled:cursor-not-allowed disabled:opacity-70 ${
                            server.status === 'Running'
                              ? 'bg-destructive text-destructive-foreground hover:bg-destructive/90'
                              : 'bg-status-running text-white hover:bg-status-running/90'
                          }`}
                        >
                          {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : server.status === 'Running' ? <Square className="h-4 w-4" /> : <Play className="h-4 w-4" />}
                        </button>
                      </TooltipTrigger>
                      <TooltipContent>{server.status === 'Running' ? labels.stop : labels.start}</TooltipContent>
                    </Tooltip>
                  ) : null}

                  <Tooltip>
                    <TooltipTrigger asChild>
                      <button
                        aria-label={labels.check}
                        onClick={() => void checkServerHealth(server.id)}
                        disabled={busy}
                        className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-border transition-colors hover:bg-accent disabled:cursor-not-allowed disabled:opacity-70"
                      >
                        {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <CheckCircle2 className="h-4 w-4" />}
                      </button>
                    </TooltipTrigger>
                    <TooltipContent>{labels.check}</TooltipContent>
                  </Tooltip>

                  {server.transport === 'http_stream' && server.auth_type === 'oauth2' ? (
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <button
                          aria-label={labels.oauth}
                          onClick={() => openAuthModal(server.id)}
                          disabled={busy}
                          className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-border transition-colors hover:bg-accent disabled:cursor-not-allowed disabled:opacity-70"
                        >
                          {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
                        </button>
                      </TooltipTrigger>
                      <TooltipContent>{labels.oauth}</TooltipContent>
                    </Tooltip>
                  ) : null}

                  <Tooltip>
                    <TooltipTrigger asChild>
                      <button
                        aria-label={labels.manageTools}
                        onClick={() => void openServerTools(server)}
                        disabled={serverToolsLoadingId === server.id}
                        className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-border transition-colors hover:bg-accent disabled:cursor-not-allowed disabled:opacity-70"
                      >
                        {serverToolsLoadingId === server.id ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Settings2 className="h-4 w-4" />}
                      </button>
                    </TooltipTrigger>
                    <TooltipContent>{labels.manageTools}</TooltipContent>
                  </Tooltip>

                    <Tooltip>
                      <TooltipTrigger asChild>
                        <button
                          aria-label={labels.serverInfo}
                          onClick={() => void inspectServer(server)}
                          disabled={inspectingServerId === server.id}
                          className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-border transition-colors hover:bg-accent disabled:cursor-not-allowed disabled:opacity-70"
                        >
                          {inspectingServerId === server.id ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Info className="h-4 w-4" />}
                        </button>
                      </TooltipTrigger>
                      <TooltipContent>{labels.serverInfo}</TooltipContent>
                    </Tooltip>

                  <Tooltip>
                    <TooltipTrigger asChild>
                      <button
                        aria-label={labels.edit}
                        onClick={() => startEditServer(server)}
                        className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-border transition-colors hover:bg-accent"
                      >
                        <Pencil className="h-4 w-4" />
                      </button>
                    </TooltipTrigger>
                    <TooltipContent>{labels.edit}</TooltipContent>
                  </Tooltip>

                  <Tooltip>
                    <TooltipTrigger asChild>
                      <button
                        aria-label={server.is_enabled ? labels.disableServer : labels.enableServer}
                        onClick={() => void setServerEnabled(server.id, !server.is_enabled)}
                        disabled={busy}
                        className={`inline-flex h-9 w-9 items-center justify-center rounded-md transition-colors disabled:cursor-not-allowed disabled:opacity-70 ${
                          server.is_enabled
                            ? 'border border-amber-500/30 bg-amber-500/10 text-amber-700 hover:bg-amber-500/20'
                            : 'border border-border bg-card text-foreground hover:bg-accent'
                        }`}
                      >
                        {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : server.is_enabled ? <Pause className="h-4 w-4" /> : <Play className="h-4 w-4" />}
                      </button>
                    </TooltipTrigger>
                    <TooltipContent>{server.is_enabled ? labels.disableServer : labels.enableServer}</TooltipContent>
                  </Tooltip>

                  <Tooltip>
                    <TooltipTrigger asChild>
                      <button
                        aria-label={labels.delete}
                        onClick={() => void deleteServer(server.id)}
                        disabled={busy}
                        className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-destructive/30 text-destructive transition-colors hover:bg-destructive/10 disabled:cursor-not-allowed disabled:opacity-70"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    </TooltipTrigger>
                    <TooltipContent>{labels.delete}</TooltipContent>
                  </Tooltip>
                  </div>
                </div>

                <div className="mt-3 flex items-center gap-2 overflow-x-auto pb-1">
                  <span className={`inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border px-2 py-1 text-xs font-medium ${statusTone(server.status)}`}>
                    {statusIcon(server.status)}
                    {server.status}
                  </span>
                  <span className={`inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border px-2 py-1 text-xs font-medium ${healthTone(server.health_status)}`}>
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    {labels.health}: {healthLabel(server.health_status, labels)}
                  </span>

                  {server.transport === 'stdio' && server.auto_start ? (
                    <span className="shrink-0 whitespace-nowrap rounded-full border border-border bg-muted px-2 py-1 text-xs text-muted-foreground">
                      {labels.autoStart}
                    </span>
                  ) : null}
                  {!server.is_enabled ? (
                    <span className="shrink-0 whitespace-nowrap rounded-full border border-amber-500/30 bg-amber-500/10 px-2 py-1 text-xs font-medium text-amber-600">
                      {labels.disabled}
                    </span>
                  ) : null}
                  {(server.disabled_tool_names?.length ?? 0) > 0 ? (
                    <span className="shrink-0 whitespace-nowrap rounded-full border border-electric-blue/30 bg-brand-solid/12 px-2 py-1 text-xs font-medium text-electric-blue">
                      {messages.disabledToolsBadge(server.disabled_tool_names.length)}
                    </span>
                  ) : null}
                  {server.transport === 'http_stream' && server.auth_type === 'oauth2' ? (
                    <span className={`shrink-0 whitespace-nowrap rounded-full border px-2 py-1 text-xs font-medium ${
                      server.oauth_connected
                        ? 'border-status-running/30 bg-status-running/12 text-status-running'
                        : 'border-amber-500/30 bg-amber-500/10 text-amber-700'
                    }`}>
                      {labels.oauth}: {server.oauth_connected ? labels.connected : labels.notConnected}
                    </span>
                  ) : null}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

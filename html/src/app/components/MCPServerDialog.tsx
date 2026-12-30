import type { FormEvent, ReactNode } from 'react';
import { LoaderCircle, Plus, Trash2 } from 'lucide-react';
import type { dictionaries } from '../i18n';
import type { KeyValuePair, ServerFormState } from '../types';
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from './ui/tabs';

type MCPServerDialogProps = {
  labels: typeof dictionaries.en.labels;
  messages: typeof dictionaries.en.messages;
  serverForm: ServerFormState;
  updateServerForm: <K extends keyof ServerFormState>(key: K, value: ServerFormState[K]) => void;
  editingServerId: number | null;
  editingServerIntegrationCatalogItemId?: string | null;
  addingServer: boolean;
  addServer: (event: FormEvent<HTMLFormElement>) => void | Promise<void>;
  installed?: ReactNode;
  authentication?: ReactNode;
  error?: string;
};

type StringListField = 'args' | 'env_passthrough';
type KeyValueField = 'env_vars' | 'headers' | 'header_env_vars';

function isSecretLikeName(name: string) {
  const normalized = name.trim().toLowerCase();
  if (!normalized) {
    return false;
  }

  return (
    normalized.includes('password') ||
    normalized.includes('passwd') ||
    normalized.includes('secret') ||
    normalized.includes('token') ||
    normalized.includes('private_key') ||
    normalized.includes('private-key') ||
    normalized.includes('api_key') ||
    normalized.includes('api-key') ||
    normalized === 'authorization'
  );
}

export function MCPServerDialog({
  labels, messages, serverForm, updateServerForm, editingServerId,
  editingServerIntegrationCatalogItemId, addingServer, addServer, installed, authentication, error,
}: MCPServerDialogProps) {
  function updateStringListField(key: StringListField, index: number, value: string) {
    updateServerForm(key, serverForm[key].map((item, position) => position === index ? value : item));
  }
  function addStringListField(key: StringListField) {
    updateServerForm(key, [...serverForm[key], '']);
  }
  function removeStringListField(key: StringListField, index: number) {
    const remaining = serverForm[key].filter((_, position) => position !== index);
    updateServerForm(key, remaining.length ? remaining : ['']);
  }
  function updateKeyValueField(key: KeyValueField, index: number, field: keyof KeyValuePair, value: string) {
    updateServerForm(key, serverForm[key].map((item, position) => position === index ? { ...item, [field]: value } : item));
  }
  function addKeyValueField(key: KeyValueField) {
    updateServerForm(key, [...serverForm[key], { key: '', value: '' }]);
  }
  function removeKeyValueField(key: KeyValueField, index: number) {
    const remaining = serverForm[key].filter((_, position) => position !== index);
    updateServerForm(key, remaining.length ? remaining : [{ key: '', value: '' }]);
  }
  function updateServerLastArg(value: string) {
    updateServerForm('args', [...serverForm.args.slice(0, -1), value]);
  }

  const form = (
    <form className="space-y-4" onSubmit={addServer}>
      <label className="block space-y-2">
        <span className="text-sm text-muted-foreground">{labels.serverName}</span>
        <input
          required
          value={serverForm.name}
          onChange={(event) => updateServerForm('name', event.target.value)}
          className="h-10 w-full rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
          placeholder={messages.serverNamePlaceholder}
        />
      </label>

      <div className="overflow-hidden rounded-xl border border-border bg-card">
        <div className="grid grid-cols-2 gap-0">
          <button
            type="button"
            onClick={() => updateServerForm('transport', 'stdio')}
            className={`h-11 text-sm font-medium transition-colors ${
              serverForm.transport === 'stdio'
                ? 'bg-muted text-foreground'
                : 'bg-transparent text-muted-foreground hover:bg-accent/60'
            }`}
          >
            {labels.stdio}
          </button>
          <button
            type="button"
            onClick={() => updateServerForm('transport', 'http_stream')}
            className={`h-11 border-l border-border text-sm font-medium transition-colors ${
              serverForm.transport === 'http_stream'
                ? 'bg-muted text-foreground'
                : 'bg-transparent text-muted-foreground hover:bg-accent/60'
            }`}
          >
            {labels.httpStreaming}
          </button>
        </div>
      </div>

      {serverForm.transport === 'stdio' ? (
        <div className="space-y-4">
          <label className="block space-y-2">
            <span className="text-sm text-muted-foreground">{labels.launchCommand}</span>
            <input
              required
              value={serverForm.command}
              onChange={(event) => updateServerForm('command', event.target.value)}
              className="h-10 w-full rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
              placeholder={messages.commandPlaceholder}
            />
          </label>

          <div className="space-y-2 rounded-xl border border-border bg-background p-4">
            <div className="text-sm text-muted-foreground">{labels.arguments}</div>
            <div className="space-y-2">
              {serverForm.args.map((arg, index) => (
                <div key={`arg-${index}`} className="flex items-center gap-2">
                  <input
                    value={arg}
                    onChange={(event) => updateStringListField('args', index, event.target.value)}
                    className="h-10 flex-1 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={messages.argumentPlaceholder}
                  />
                  <button
                    type="button"
                    onClick={() => removeStringListField('args', index)}
                    className="inline-flex h-10 w-10 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              ))}
            </div>
            <button
              type="button"
              onClick={() => addStringListField('args')}
              className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-md bg-muted px-4 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <Plus className="h-4 w-4" />
              {labels.addArgument}
            </button>
          </div>

          <div className="space-y-2 rounded-xl border border-border bg-background p-4">
            <div className="text-sm text-muted-foreground">{labels.environmentVariables}</div>
            <div className="space-y-2">
              {serverForm.env_vars.map((pair, index) => (
                <div key={`env-${index}`} className="grid grid-cols-[1fr_1fr_auto] gap-2">
                  <input
                    value={pair.key}
                    onChange={(event) => updateKeyValueField('env_vars', index, 'key', event.target.value)}
                    className="h-10 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={labels.key}
                  />
                  <input
                    type={isSecretLikeName(pair.key) ? 'password' : 'text'}
                    value={pair.value}
                    onChange={(event) => updateKeyValueField('env_vars', index, 'value', event.target.value)}
                    className="h-10 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={labels.value}
                  />
                  <button
                    type="button"
                    onClick={() => removeKeyValueField('env_vars', index)}
                    className="inline-flex h-10 w-10 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              ))}
            </div>
            <button
              type="button"
              onClick={() => addKeyValueField('env_vars')}
              className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-md bg-muted px-4 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <Plus className="h-4 w-4" />
              {labels.addEnvironmentVariable}
            </button>
          </div>

          <div className="space-y-2 rounded-xl border border-border bg-background p-4">
            <div className="text-sm text-muted-foreground">{labels.environmentVariablePassthrough}</div>
            <div className="space-y-2">
              {serverForm.env_passthrough.map((value, index) => (
                <div key={`env-pass-${index}`} className="flex items-center gap-2">
                  <input
                    value={value}
                    onChange={(event) => updateStringListField('env_passthrough', index, event.target.value)}
                    className="h-10 flex-1 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={messages.envPassthroughPlaceholder}
                  />
                  <button
                    type="button"
                    onClick={() => removeStringListField('env_passthrough', index)}
                    className="inline-flex h-10 w-10 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              ))}
            </div>
            <button
              type="button"
              onClick={() => addStringListField('env_passthrough')}
              className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-md bg-muted px-4 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <Plus className="h-4 w-4" />
              {labels.addVariable}
            </button>
          </div>

          <label className="block space-y-2">
            <span className="text-sm text-muted-foreground">{labels.workingDirectory}</span>
            <input
              value={serverForm.working_dir}
              onChange={(event) => updateServerForm('working_dir', event.target.value)}
              className="h-10 w-full rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
              placeholder={messages.workingDirectoryPlaceholder}
            />
          </label>

          {editingServerIntegrationCatalogItemId === 'filesystem' ? (
            <div className="space-y-2 rounded-xl border border-electric-blue/20 bg-brand-solid/8 p-4">
              <div className="text-sm font-medium text-electric-blue">Shared Folder</div>
              <p className="text-sm text-muted-foreground">
                Filesystem MCP uses this folder path as its main accessible directory.
              </p>
              <input
                value={serverForm.args[serverForm.args.length - 1] ?? ''}
                onChange={(event) => updateServerLastArg(event.target.value)}
                className="h-10 w-full rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                placeholder="/srv/projects/example-service"
              />
            </div>
          ) : null}

          <label className="flex items-center gap-3 rounded-md border border-border bg-background px-3 py-3 text-sm">
            <input
              type="checkbox"
              checked={serverForm.auto_start}
              onChange={(event) => updateServerForm('auto_start', event.target.checked)}
              className="h-4 w-4 rounded border-border"
            />
            {labels.autoStart}
          </label>
        </div>
      ) : (
        <div className="space-y-4">
          <label className="block space-y-2">
            <span className="text-sm text-muted-foreground">{labels.url}</span>
            <input
              required
              value={serverForm.url}
              onChange={(event) => updateServerForm('url', event.target.value)}
              className="h-10 w-full rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
              placeholder={messages.urlPlaceholder}
            />
          </label>

          <label className="block space-y-2">
            <span className="text-sm text-muted-foreground">{labels.bearerTokenEnvironmentVariable}</span>
            <input
              value={serverForm.bearer_token_env_var}
              onChange={(event) => updateServerForm('bearer_token_env_var', event.target.value)}
              className="h-10 w-full rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
              placeholder={messages.bearerTokenPlaceholder}
            />
          </label>

          {authentication ?? (
            <div className="space-y-3 rounded-xl border border-border bg-background p-4">
              <div className="text-sm text-muted-foreground">Authentication</div>
              <div className="rounded-lg border border-electric-blue/20 bg-brand-solid/8 px-3 py-3 text-sm text-muted-foreground">
                Custom remote servers now default to direct URL, bearer env, and headers. OAuth-based remote integrations should be added from the Market tab.
              </div>
              {serverForm.auth_type === 'oauth2' ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-3 text-sm text-amber-700">
                  This server already uses OAuth. Save to keep the existing OAuth settings, then manage connection state from the server OAuth panel.
                </div>
              ) : null}
            </div>
          )}

          <div className="space-y-2 rounded-xl border border-border bg-background p-4">
            <div className="text-sm text-muted-foreground">{labels.headers}</div>
            <div className="space-y-2">
              {serverForm.headers.map((pair, index) => (
                <div key={`header-${index}`} className="grid grid-cols-[1fr_1fr_auto] gap-2">
                  <input
                    value={pair.key}
                    onChange={(event) => updateKeyValueField('headers', index, 'key', event.target.value)}
                    className="h-10 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={labels.key}
                  />
                  <input
                    value={pair.value}
                    onChange={(event) => updateKeyValueField('headers', index, 'value', event.target.value)}
                    className="h-10 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={labels.value}
                  />
                  <button
                    type="button"
                    onClick={() => removeKeyValueField('headers', index)}
                    className="inline-flex h-10 w-10 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              ))}
            </div>
            <button
              type="button"
              onClick={() => addKeyValueField('headers')}
              className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-md bg-muted px-4 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <Plus className="h-4 w-4" />
              {labels.addHeader}
            </button>
          </div>

          <div className="space-y-2 rounded-xl border border-border bg-background p-4">
            <div className="text-sm text-muted-foreground">{labels.headersFromEnvironmentVariables}</div>
            <div className="space-y-2">
              {serverForm.header_env_vars.map((pair, index) => (
                <div key={`header-env-${index}`} className="grid grid-cols-[1fr_1fr_auto] gap-2">
                  <input
                    value={pair.key}
                    onChange={(event) => updateKeyValueField('header_env_vars', index, 'key', event.target.value)}
                    className="h-10 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={labels.key}
                  />
                  <input
                    value={pair.value}
                    onChange={(event) => updateKeyValueField('header_env_vars', index, 'value', event.target.value)}
                    className="h-10 rounded-md border border-border bg-input-background px-3 text-sm outline-none transition-colors focus:border-electric-blue"
                    placeholder={labels.value}
                  />
                  <button
                    type="button"
                    onClick={() => removeKeyValueField('header_env_vars', index)}
                    className="inline-flex h-10 w-10 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              ))}
            </div>
            <button
              type="button"
              onClick={() => addKeyValueField('header_env_vars')}
              className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-md bg-muted px-4 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <Plus className="h-4 w-4" />
              {labels.addVariable}
            </button>
          </div>
        </div>
      )}

      <button
        type="submit"
        disabled={addingServer}
        className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-md bg-brand-solid px-4 text-sm font-medium text-white transition-colors hover:bg-brand-solid/90 disabled:cursor-not-allowed disabled:opacity-70"
      >
        {addingServer ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}
        {editingServerId ? 'Save Server' : labels.addServer}
      </button>
    </form>
  );

  return (
    <DialogContent className="sm:max-w-3xl">
      <DialogHeader>
        <DialogTitle>{editingServerId ? 'Edit MCP Server' : labels.addServer}</DialogTitle>
        <DialogDescription>{messages.addServerDescription}</DialogDescription>
      </DialogHeader>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {installed ? (
        <Tabs defaultValue="stdio_http" className="space-y-4">
          <TabsList className="grid h-auto w-full grid-cols-2 rounded-xl border border-border bg-background p-1">
            <TabsTrigger
              value="stdio_http"
              className="rounded-lg px-3 py-2 text-sm font-medium text-muted-foreground transition-all data-[state=active]:bg-brand-solid data-[state=active]:text-white data-[state=active]:shadow-md data-[state=active]:shadow-electric-blue/20"
            >
              STDIO / HTTP
            </TabsTrigger>
            <TabsTrigger
              value="installed"
              className="rounded-lg px-3 py-2 text-sm font-medium text-muted-foreground transition-all data-[state=active]:bg-brand-solid data-[state=active]:text-white data-[state=active]:shadow-md data-[state=active]:shadow-electric-blue/20"
            >
              Installed
            </TabsTrigger>
          </TabsList>
          <TabsContent value="stdio_http" className="space-y-4">{form}</TabsContent>
          <TabsContent value="installed" className="space-y-4">{installed}</TabsContent>
        </Tabs>
      ) : form}
    </DialogContent>
  );
}

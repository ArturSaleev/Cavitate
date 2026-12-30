import { useMemo, useState, type Dispatch, type FormEvent, type SetStateAction } from 'react';
import { LoaderCircle, Plus } from 'lucide-react';
import type { dictionaries } from '../i18n';
import {
  applyProjectDefaultsToInstallValues, catalogConfigFields, catalogEnvFields,
  normalizeEnvConfig, normalizeInstallConfig, type CatalogConfigField,
  type CatalogItem, type InstalledPackage,
} from '../market';
import { Input } from './ui/input';

export function InstalledMCPServers({
  labels, messages, selectedProject, catalogItems, installedPackages, addingCatalogItemId,
  onPerformCatalogInstall, onActionError, onClose, onAttachExisting, addLabel,
}: {
  labels: typeof dictionaries.en.labels;
  messages: typeof dictionaries.en.messages;
  selectedProject: { project_id: number; name: string; root_path: string; installed_integrations?: Array<{ catalog_item_id: string }> };
  catalogItems: CatalogItem[];
  installedPackages: InstalledPackage[];
  addingCatalogItemId: string | null;
  onPerformCatalogInstall: (item: CatalogItem, projectId: number, config: Record<string, unknown>) => Promise<boolean>;
  onActionError: (message: string | null) => void;
  onClose: () => void;
  onAttachExisting?: (item: CatalogItem) => Promise<boolean>;
  addLabel?: string;
}) {
  const [installedConfigItem, setInstalledConfigItem] = useState<CatalogItem | null>(null);
  const [installedConfigValues, setInstalledConfigValues] = useState<Record<string, string>>({});
  const [installedEnvValues, setInstalledEnvValues] = useState<Record<string, string>>({});

  const installedCatalogItems = useMemo(() => {
    const installedPackageIDs = new Set(
      installedPackages
        .filter((pkg) => pkg.status === 'installed')
        .map((pkg) => pkg.catalog_item_id),
    );

    return catalogItems
      .filter((item) => installedPackageIDs.has(item.id))
      .sort((left, right) => left.name.localeCompare(right.name));
  }, [catalogItems, installedPackages]);

  const projectCatalogIDs = useMemo(
    () => new Set((selectedProject.installed_integrations ?? []).map((integration) => integration.catalog_item_id)),
    [selectedProject.installed_integrations],
  );

  const installedConfigFields = installedConfigItem ? catalogConfigFields(installedConfigItem) : [];
  const installedEnvFields = installedConfigItem ? catalogEnvFields(installedConfigItem) : [];
  const selectedProjectOption = {
    project_id: selectedProject.project_id,
    name: selectedProject.name,
    root_path: selectedProject.root_path,
  };

  function openInstalledConfig(item: CatalogItem) {
    const fields = catalogConfigFields(item);
    const envFields = catalogEnvFields(item);
    const baseValues = Object.fromEntries(fields.map((field) => [field.key, field.defaultValue]));
    const baseEnvValues = Object.fromEntries(envFields.map((field) => [field.key, field.defaultValue]));

    setInstalledConfigItem(item);
    setInstalledConfigValues(
      applyProjectDefaultsToInstallValues(baseValues, fields, selectedProjectOption),
    );
    setInstalledEnvValues(baseEnvValues);
  }

  async function addInstalledItem(item: CatalogItem) {
    if (projectCatalogIDs.has(item.id) && onAttachExisting) {
      if (await onAttachExisting(item)) onClose();
      return;
    }

    const fields = catalogConfigFields(item);
    const envFields = catalogEnvFields(item);
    if (fields.length > 0 || envFields.length > 0) {
      openInstalledConfig(item);
      return;
    }

    await onPerformCatalogInstall(item, selectedProject.project_id, {});
  }

  async function submitInstalledConfig(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!installedConfigItem) {
      onActionError('Installed MCP server is not selected.');
      return;
    }

    const config = normalizeInstallConfig(installedConfigFields, installedConfigValues);
    const env = {
      ...(config.env && typeof config.env === 'object' ? (config.env as Record<string, string>) : {}),
      ...normalizeEnvConfig(installedEnvFields, installedEnvValues),
    };
    if (Object.keys(env).length > 0) {
      config.env = env;
    }

    const success = await onPerformCatalogInstall(
      installedConfigItem,
      selectedProject.project_id,
      config,
    );
    if (success) {
      setInstalledConfigItem(null);
      setInstalledConfigValues({});
      setInstalledEnvValues({});
      onClose();
    }
  }

  function renderInstalledConfigField(
    field: CatalogConfigField,
    values: Record<string, string>,
    setValues: Dispatch<SetStateAction<Record<string, string>>>,
    prefix: string,
  ) {
    return (
      <label key={`${prefix}-${field.key}`} className="block space-y-2">
        <span className="text-sm text-muted-foreground">
          {field.label}
          {field.required ? ' *' : ''}
        </span>
        {field.description ? (
          <span className="block text-xs text-muted-foreground">{field.description}</span>
        ) : null}
        {field.type === 'array' ? (
          <textarea
            value={values[field.key] ?? ''}
            onChange={(event) => setValues((current) => ({ ...current, [field.key]: event.target.value }))}
            rows={4}
            className="w-full rounded-md border border-border bg-input-background px-3 py-2 text-sm outline-none transition-colors focus:border-electric-blue"
            placeholder={messages.oneValuePerLine}
            required={field.required}
          />
        ) : (
          <Input
            type={field.secret ? 'password' : 'text'}
            value={values[field.key] ?? ''}
            onChange={(event) => setValues((current) => ({ ...current, [field.key]: event.target.value }))}
            className="h-10"
            required={field.required}
          />
        )}
      </label>
    );
  }

  return <>
      {installedCatalogItems.length === 0 ? (
        <div className="rounded-xl border border-dashed border-border bg-background px-4 py-8 text-center text-sm text-muted-foreground">
          No installed MCP servers yet. Install a server from Market first.
        </div>
      ) : installedConfigItem ? (
        <form className="space-y-4" onSubmit={submitInstalledConfig}>
          <div className="rounded-xl border border-border bg-background p-4">
            <div className="font-medium">{installedConfigItem.name}</div>
            <p className="mt-1 text-sm text-muted-foreground">
              {installedConfigItem.description || 'Configure this installed server for the current project.'}
            </p>
            {selectedProject.root_path ? (
              <div className="mt-2 text-xs text-muted-foreground">
                Current project folder: {selectedProject.root_path}
              </div>
            ) : null}
          </div>

          {installedConfigFields.map((field) =>
            renderInstalledConfigField(field, installedConfigValues, setInstalledConfigValues, 'installed-config'),
          )}

          {installedEnvFields.length > 0 ? (
            <div className="space-y-4 rounded-xl border border-border bg-background p-4">
              <div>
                <div className="text-sm font-medium">{labels.environmentVariables}</div>
                <div className="mt-1 text-xs text-muted-foreground">{messages.envSchemaDescription}</div>
              </div>
              {installedEnvFields.map((field) => (
                <div key={`installed-env-wrap-${field.key}`} className="space-y-1">
                  <code className="block text-xs text-electric-blue">{field.key}</code>
                  {renderInstalledConfigField(field, installedEnvValues, setInstalledEnvValues, 'installed-env')}
                </div>
              ))}
            </div>
          ) : null}

          <div className="flex flex-col gap-2 sm:flex-row">
            <button
              type="button"
              onClick={() => {
                setInstalledConfigItem(null);
                setInstalledConfigValues({});
                setInstalledEnvValues({});
              }}
              className="inline-flex h-10 flex-1 items-center justify-center rounded-md border border-border px-4 text-sm font-medium transition-colors hover:bg-accent"
            >
              Back to installed
            </button>
            <button
              type="submit"
              disabled={addingCatalogItemId === installedConfigItem.id}
              className="inline-flex h-10 flex-1 items-center justify-center gap-2 rounded-md bg-brand-solid px-4 text-sm font-medium text-white transition-colors hover:bg-brand-solid/90 disabled:cursor-not-allowed disabled:opacity-70"
            >
              {addingCatalogItemId === installedConfigItem.id ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}
              {addLabel ?? labels.addToProject}
            </button>
          </div>
        </form>
      ) : (
        <div className="grid gap-3">
          {installedCatalogItems.map((item) => {
            const packageInfo = installedPackages.find((pkg) => pkg.catalog_item_id === item.id && pkg.status === 'installed') ?? null;
            const alreadyInProject = projectCatalogIDs.has(item.id);
            const busy = addingCatalogItemId === item.id;
            const primaryValue = item.transport === 'stdio'
              ? [item.command, ...(item.args ?? [])].filter(Boolean).join(' ')
              : item.mcp_url || 'No endpoint';

            return (
              <div key={`installed-${item.id}`} className="rounded-xl border border-border bg-background p-4">
                <div className="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
                  <div className="min-w-0 flex-1">
                    <div className="font-medium">{item.name}</div>
                    <div className="mt-1 text-sm text-muted-foreground">
                      {item.description || 'Installed MCP server from Market.'}
                    </div>
                    <div className="mt-3 flex flex-wrap gap-2">
                      <span className="rounded-full border border-border bg-muted px-2 py-1 text-xs text-muted-foreground">
                        {item.transport === 'stdio' ? 'STDIO' : item.transport}
                      </span>
                      <span className="rounded-full border border-border bg-muted px-2 py-1 text-xs text-muted-foreground">
                        {item.runtime.type || 'runtime'}
                      </span>
                      {alreadyInProject ? (
                        <span className="rounded-full border border-electric-blue/30 bg-brand-solid/12 px-2 py-1 text-xs font-medium text-electric-blue">
                          Already in project
                        </span>
                      ) : null}
                    </div>
                    <code className="mt-3 block overflow-x-auto rounded-md bg-card px-3 py-2 text-xs text-electric-blue">
                      {primaryValue || 'No command'}
                    </code>
                    {packageInfo?.install_dir ? (
                      <div className="mt-2 text-xs text-muted-foreground">
                        Installed at: {packageInfo.install_dir}
                      </div>
                    ) : null}
                  </div>
                  <button
                    type="button"
                    onClick={() => void addInstalledItem(item)}
                    disabled={busy || !item.enabled}
                    className="inline-flex h-10 shrink-0 items-center justify-center gap-2 rounded-md bg-brand-solid px-4 text-sm font-medium text-white transition-colors hover:bg-brand-solid/90 disabled:cursor-not-allowed disabled:opacity-70"
                  >
                    {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}
                    {addLabel ?? labels.addToProject}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
  </>;
}

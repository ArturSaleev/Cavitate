import {Check, Library, Plus, RefreshCw, Trash2, X} from 'lucide-react';
import {TooltipIconButton} from './ui/tooltip-icon-button';
import { useEffect, useState, type FormEvent } from 'react';
import { dictionaries, type Language } from '../i18n';
import { InstalledMCPServers } from './InstalledMCPServers';
import type { CatalogItem, InstalledPackage } from '../market';
import { MCPServerDialog } from './MCPServerDialog';
import type { ProjectStatus, ServerStatus, ServerFormState } from '../types';
import type { Skill } from '../skills';
import type { AgentSettings } from './AgentChatTree';
import { CLIView, type CLIEntry } from './CLIView';
import { SkillsView } from './SkillsView';
import { apiRequest } from '../utils/api';
import { serverStatusToForm } from '../utils/mcpServerForm';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from './ui/dialog';

const button = 'rounded-xl border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'w-full rounded-xl border border-border bg-background px-3 py-2 text-sm';
const card = 'space-y-3 rounded-2xl border border-border bg-card p-4';
type Section = 'skillIds' | 'cliIds' | 'mcpIds';
const freshServer = (): ServerFormState => ({ name: '', transport: 'stdio', command: '', args: [''], env_vars: [{ key: '', value: '' }], env_passthrough: [''], working_dir: '', url: '', headers: [{ key: '', value: '' }], header_env_vars: [{ key: '', value: '' }], bearer_token_env_var: '', auth_type: 'none', oauth_provider: '', oauth_authorize_url: '', oauth_token_url: '', oauth_refresh_url: '', oauth_client_id: '', oauth_client_secret: '', oauth_scopes: [''], auto_start: false });

export function AgentResourceSettings({ language, projectID, section, settings, onChange }: {
  language: Language; projectID: number; section: Section; settings: AgentSettings; onChange: (changes: Partial<AgentSettings>) => void;
}) {
  const ru = language === 'ru';
  const [skillPicker, setSkillPicker] = useState(false);
  const [skillSelection, setSkillSelection] = useState<string[]>([]);
  const [skillQuery, setSkillQuery] = useState('');
  const [skillsLoaded, setSkillsLoaded] = useState(false);
  const [skills, setSkills] = useState<Skill[]>([]);
  const [clis, setCLIs] = useState<CLIEntry[]>([]);
  const [mcpProject, setMCPProject] = useState<ProjectStatus>();
  const [catalogItems, setCatalogItems] = useState<CatalogItem[]>([]);
  const [installedPackages, setInstalledPackages] = useState<InstalledPackage[]>([]);
  const [addingCatalogItemId, setAddingCatalogItemId] = useState<string | null>(null);
  const [servers, setServers] = useState<ServerStatus[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [library, setLibrary] = useState(false);
  const [customSkill, setCustomSkill] = useState(false);
  const [skillDraft, setSkillDraft] = useState({ name: '', description: '', instructions: '' });
  const [editor, setEditor] = useState(false);
  const [editing, setEditing] = useState<number>();
  const [server, setServer] = useState(freshServer);
  const [oauthURL, setOAuthURL] = useState('');
  const [toolsServer, setToolsServer] = useState<number>();
  const [tools, setTools] = useState<Array<{ name: string; description: string; enabled: boolean }>>([]);
  const [directoryDraft, setDirectoryDraft] = useState('');
  const api = <T,>(path: string, init?: RequestInit) => apiRequest<T>(path, status => `HTTP ${status}`, init);
  async function load(signal?: AbortSignal) {
    if (section === 'skillIds') {setSkills((await api<{ items: Skill[] }>('/api/skills', { signal })).items); setSkillsLoaded(true);}
    if (section === 'cliIds') setCLIs((await api<{ items: CLIEntry[] }>('/api/cli', { signal })).items);
    if (section === 'mcpIds') {
      const projects = await api<ProjectStatus[]>('/api/projects', { signal });
      const project = projects.find(p => p.project_id === projectID);
      setMCPProject(project);
      setServers(project?.servers ?? []);
    }
  }
  useEffect(() => { const controller = new AbortController(); void load(controller.signal).catch(cause => { if (!controller.signal.aborted) setError(cause.message); }); return () => controller.abort(); }, [projectID, section]);
  async function action(fn: () => Promise<void>) {
    setBusy(true); setError('');
    try { await fn(); } catch (cause) { setError(cause instanceof Error ? cause.message : String(cause)); }
    finally { setBusy(false); }
  }
  function toggle(id: string | number, enabled: boolean) {
    const values = settings[section] as Array<string | number>;
    onChange({ [section]: enabled ? [...values.filter(value => value !== id), id] : values.filter(value => value !== id) });
  }
  async function saveCustomSkill(event: FormEvent) {
    event.preventDefault();
    await action(async () => {
      const item = await api<Skill>('/api/skills/custom', { method: 'POST', body: JSON.stringify(skillDraft) });
      setSkills(current => current.some(skill => skill.id === item.id) ? current : [...current, item]);
      onChange({ skillIds: [...new Set([...settings.skillIds, item.id])] });
      setSkillDraft({ name: '', description: '', instructions: '' });
      setCustomSkill(false);
    });
  }

  function editServer(item?: ServerStatus) {
    setError('');
    setServer(item ? serverStatusToForm(item) : freshServer());
    setEditing(item?.id);
    setEditor(true);
  }
  useEffect(() => {
    if (!editor) return;
    const controller = new AbortController();
    const signal = controller.signal;
    void Promise.all([
      api<{ items: CatalogItem[] }>('/api/catalog/items', { signal }),
      api<{ items: InstalledPackage[] }>('/api/packages', { signal }),
    ]).then(([catalog, packages]) => {
      setCatalogItems(catalog.items);
      setInstalledPackages(packages.items);
    }).catch(cause => {
      if (!signal.aborted) setError(cause instanceof Error ? cause.message : String(cause));
    });
    return () => controller.abort();
  }, [editor]);

  function attachInstalled(item: CatalogItem, project: ProjectStatus) {
    const serverID = project.installed_integrations.find(entry => entry.catalog_item_id === item.id)?.server_id;
    if (!serverID || !project.servers.some(candidate => candidate.id === serverID)) {
      setError(ru ? 'Не удалось найти сервер установленного пакета.' : 'Could not find the installed package server.');
      return false;
    }
    onChange({ mcpIds: [...new Set([...settings.mcpIds, serverID])] });
    setMCPProject(project);
    setServers(project.servers);
    setEditor(false);
    return true;
  }

  async function installForAgent(item: CatalogItem, targetProjectID: number, config: Record<string, unknown>) {
    setAddingCatalogItemId(item.id);
    setError('');
    try {
      const project = await api<ProjectStatus>(`/api/catalog/items/${encodeURIComponent(item.id)}/add-to-project`, {
        method: 'POST',
        body: JSON.stringify({ project_id: targetProjectID, name: item.name, config }),
      });
      return attachInstalled(item, project);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
      return false;
    } finally {
      setAddingCatalogItemId(null);
    }
  }

  async function saveServer(event: FormEvent) {
    event.preventDefault();
    await action(async () => {
      const payload = { ...server, auth_type: server.transport === 'stdio' ? 'none' : server.auth_type };
      const updated = await api<ProjectStatus>(editing ? `/api/servers/${editing}` : `/api/projects/${projectID}/servers`, { method: editing ? 'PUT' : 'POST', body: JSON.stringify(payload) });
      if (!editing) {
        const added = updated.servers.filter(item => item.name === server.name && !servers.some(previous => previous.id === item.id)).slice(-1);
        onChange({ mcpIds: [...settings.mcpIds, ...added.map(item => item.id)] });
      }
      setMCPProject(updated);
      setServers(updated.servers);
      setEditor(false);
    });
  }
  async function serverAction(id: number, operation: string) {
    await action(async () => {
      const response = await api<unknown>(`/api/servers/${id}/${operation}`, { method: 'POST' });
      if (operation === 'oauth-start' && response && typeof response === 'object' && 'auth_url' in response) setOAuthURL(String(response.auth_url));
      await load();
    });
  }
  const selectedServers = servers.filter(item => settings.mcpIds.includes(item.id));
  return <div className="space-y-4">
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {oauthURL && <a className={button} href={oauthURL} target="_blank" rel="noreferrer">{ru ? 'Открыть авторизацию OAuth' : 'Open OAuth sign-in'}</a>}
    <div className="flex flex-wrap gap-2">
      {section === 'skillIds' ? <TooltipIconButton label={ru ? 'Обновить Skills' : 'Refresh Skills'} disabled={busy} onClick={() => void action(() => load())}><RefreshCw aria-hidden="true"/></TooltipIconButton> : <button className={button} disabled={busy} onClick={() => void action(() => load())}>{ru ? 'Обновить' : 'Refresh'}</button>}
      {section === 'skillIds' && <TooltipIconButton label={ru ? 'Каталог и настройка Skills' : 'Skill library and settings'} onClick={() => setLibrary(true)}><Library aria-hidden="true"/></TooltipIconButton>}
      {section === 'cliIds' && <button className={button} onClick={() => setLibrary(true)}>{ru ? 'Добавить или настроить CLI' : 'Add or configure CLI'}</button>}
      {section === 'skillIds' && <button className={button} disabled={busy} aria-expanded={customSkill} onClick={() => setCustomSkill(!customSkill)}>
        {ru ? 'Создать свой скилл' : 'Create custom skill'}
      </button>}
      {section === 'mcpIds' && <button className={button} onClick={() => editServer()}>{ru ? 'Добавить MCP-сервер' : 'Add MCP server'}</button>}
    </div>
    {section === 'skillIds' && customSkill && <form className={card} onSubmit={saveCustomSkill}>
      <h3 className="font-semibold">{ru ? 'Свой скилл' : 'Custom skill'}</h3>
      <label className="block space-y-1 text-sm">
        <span>{ru ? 'Название скилла' : 'Skill name'}</span>
        <input className={field} required maxLength={120} value={skillDraft.name}
               onChange={event => setSkillDraft({ ...skillDraft, name: event.target.value })} />
      </label>
      <label className="block space-y-1 text-sm">
        <span>{ru ? 'Описание (необязательно)' : 'Description (optional)'}</span>
        <input className={field} maxLength={500} value={skillDraft.description}
               onChange={event => setSkillDraft({ ...skillDraft, description: event.target.value })} />
      </label>
      <label className="block space-y-1 text-sm">
        <span>{ru ? 'Инструкции скилла' : 'Skill instructions'}</span>
        <textarea className={`${field} min-h-48 resize-y`} required value={skillDraft.instructions}
                  onChange={event => setSkillDraft({ ...skillDraft, instructions: event.target.value })} />
      </label>
      <button className={button} disabled={busy || !skillDraft.name.trim() || !skillDraft.instructions.trim()}>
        {ru ? 'Сохранить и подключить' : 'Save and attach'}
      </button>
    </form>}
    {section === 'skillIds' && <>
      <div className={card}>
        <div className="flex items-center justify-between gap-3">
          <h3 className="font-semibold">{ru ? 'Skills агента' : 'Agent Skills'} · {settings.skillIds.length}</h3>
          <TooltipIconButton label={ru ? 'Выбрать Skills' : 'Select Skills'} disabled={busy || !skillsLoaded} onClick={() => {
            setSkillSelection([...settings.skillIds]); setSkillQuery(''); setSkillPicker(true);
          }}><Plus aria-hidden="true"/></TooltipIconButton>
        </div>
        {!settings.skillIds.length && <p className="text-sm text-muted-foreground">{ru ? 'Skills не выбраны. Нажмите «+», чтобы подключить установленные Skills.' : 'No Skills selected. Use “+” to attach installed Skills.'}</p>}
        {settings.skillIds.map(id => {
          const item = skills.find(skill => skill.id === id);
          return <div key={id} className="flex items-start gap-3 rounded-xl border border-border p-3">
            <div className="min-w-0 flex-1"><p className="break-words font-medium">{item?.name ?? id}</p>
              <p className="text-sm text-muted-foreground">{item?.description ?? (skillsLoaded ? (ru ? 'Skill отсутствует в установленных. Назначение сохранено.' : 'Skill is missing from the installed library. Assignment preserved.') : (ru ? 'Загрузка…' : 'Loading…'))}</p>
            </div>
            <TooltipIconButton label={ru ? 'Отключить Skill у агента' : 'Detach Skill from agent'} disabled={busy} onClick={() => toggle(id, false)}><Trash2 aria-hidden="true"/></TooltipIconButton>
          </div>;
        })}
      </div>
      <Dialog open={skillPicker} onOpenChange={setSkillPicker}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader><DialogTitle>{ru ? 'Выбрать Skills для агента' : 'Select agent Skills'}</DialogTitle>
            <DialogDescription>{ru ? 'Выберите из установленных Skills. Изменения применятся после подтверждения.' : 'Choose from installed Skills. Changes apply after confirmation.'}</DialogDescription></DialogHeader>
          <input className={field} value={skillQuery} onChange={event => setSkillQuery(event.target.value)} placeholder={ru ? 'Поиск по названию и описанию' : 'Search names and descriptions'} aria-label={ru ? 'Поиск Skills' : 'Search Skills'}/>
          <div className="max-h-[50vh] space-y-2 overflow-y-auto">
            {skills.filter(item => `${item.name} ${item.description ?? ''}`.toLocaleLowerCase().includes(skillQuery.trim().toLocaleLowerCase())).map(item => <label key={item.id} className="flex cursor-pointer items-start gap-3 rounded-xl border border-border p-3">
              <input type="checkbox" checked={skillSelection.includes(item.id)} onChange={event => setSkillSelection(current => event.target.checked ? [...new Set([...current, item.id])] : current.filter(id => id !== item.id))}/>
              <span className="min-w-0"><span className="break-words font-medium">{item.name}</span><span className="block text-sm text-muted-foreground">{item.description}</span></span>
            </label>)}
            {!skills.some(item => `${item.name} ${item.description ?? ''}`.toLocaleLowerCase().includes(skillQuery.trim().toLocaleLowerCase())) && <p className="text-sm text-muted-foreground">{ru ? 'Skills не найдены. Установить их можно в каталоге Skills.' : 'No Skills found. Install Skills from the Skill library.'}</p>}
          </div>
          <div className="flex items-center justify-end gap-2">
            <span className="mr-auto text-sm text-muted-foreground">{ru ? 'Выбрано' : 'Selected'}: {skillSelection.length}</span>
            <TooltipIconButton label={ru ? 'Отмена' : 'Cancel'} onClick={() => setSkillPicker(false)}><X aria-hidden="true"/></TooltipIconButton>
            <TooltipIconButton label={ru ? 'Применить выбор' : 'Apply selection'} onClick={() => {onChange({skillIds: skillSelection}); setSkillPicker(false);}}><Check aria-hidden="true"/></TooltipIconButton>
          </div>
        </DialogContent>
      </Dialog>
    </>}
    {section === 'cliIds' && <>
      <fieldset className={card}><legend className="font-semibold">{ru ? 'Рабочие папки CLI агента' : 'Agent CLI working folders'}</legend>
        <div className="flex gap-4">{(['restricted', 'all'] as const).map(mode => <label key={mode} className="flex gap-2 text-sm"><input type="radio" name="agent-cli-mode" checked={(settings.cliWorkdirMode || 'restricted') === mode} onChange={() => onChange({ cliWorkdirMode: mode })} />{mode === 'all' ? ru ? 'Все папки' : 'All folders' : ru ? 'Указанные папки и подкаталоги' : 'Listed folders and subfolders'}</label>)}</div>
        {settings.cliWorkdirMode !== 'all' && <>
          {(settings.cliAllowedDirectories ?? []).map(path => <div key={path} className="flex gap-2"><code className="min-w-0 flex-1 break-all text-sm">{path}</code><button className={button} onClick={() => onChange({ cliAllowedDirectories: settings.cliAllowedDirectories?.filter(value => value !== path) })}>{ru ? 'Удалить папку' : 'Remove folder'}</button></div>)}
          <form className="flex gap-2" onSubmit={event => { event.preventDefault(); const path = directoryDraft.trim(); if (!path) return; if (!path.startsWith('/') && !/^[A-Za-z]:[\\/]/.test(path) && !path.startsWith('\\\\')) { setError(ru ? 'Укажите абсолютный путь к папке' : 'Enter an absolute folder path'); return; } onChange({ cliWorkdirMode: 'restricted', cliAllowedDirectories: [...new Set([...(settings.cliAllowedDirectories ?? []), path])] }); setDirectoryDraft(''); }}><input className={field} aria-label={ru ? 'Абсолютный путь к папке' : 'Absolute folder path'} value={directoryDraft} onChange={e => setDirectoryDraft(e.target.value)} /><button className={button} disabled={!directoryDraft.trim()}>{ru ? 'Добавить папку' : 'Add folder'}</button></form>
        </>}
        <p className="text-xs text-muted-foreground">{ru ? 'Выбор рабочей папки не является файловой песочницей. Агент может выполнять только операции и аргументы, разрешённые в реестре CLI.' : 'Working folders do not provide filesystem isolation. The agent can only execute operations and arguments allowed in the CLI registry.'}</p>
      </fieldset>
      {clis.filter(item => item.is_enabled).map(item => <label key={item.id} className="flex items-start gap-3 rounded-xl border border-border p-3"><input type="checkbox" checked={settings.cliIds.includes(item.id)} onChange={e => toggle(item.id, e.target.checked)} /><span><span className="font-medium">{item.name}</span><span className="block text-sm text-muted-foreground">{item.description}</span><code className="text-xs">{item.binary} · {item.operations.map(op => op.command).join(', ')}</code></span></label>)}
    </>}
    {section === 'mcpIds' && <>
      {selectedServers.map(item => <article key={item.id} className={card}>
        <div><h3 className="font-semibold">{item.name}</h3><p className="text-sm text-muted-foreground">{item.transport} · {item.health_status} · {item.status}</p>{item.health_error && <p className="text-sm text-destructive">{item.health_error}</p>}</div>
        <div className="flex flex-wrap gap-2">
          <button className={button} onClick={() => editServer(item)}>{ru ? 'Настроить' : 'Configure'}</button>
          <button className={button} disabled={busy} onClick={() => void serverAction(item.id, item.is_enabled ? 'disable' : 'enable')}>{item.is_enabled ? ru ? 'Отключить' : 'Disable' : ru ? 'Включить' : 'Enable'}</button>
          <button className={button} disabled={busy} onClick={() => void serverAction(item.id, 'check')}>{ru ? 'Проверить соединение' : 'Check connection'}</button>
          {item.transport === 'stdio' && <button className={button} disabled={busy} onClick={() => void serverAction(item.id, item.status === 'Running' ? 'stop' : 'start')}>{item.status === 'Running' ? ru ? 'Остановить' : 'Stop' : ru ? 'Запустить' : 'Start'}</button>}
          {item.auth_type === 'oauth2' && <button className={button} disabled={busy} onClick={() => void serverAction(item.id, item.oauth_connected ? 'oauth-disconnect' : 'oauth-start')}>{item.oauth_connected ? ru ? 'Выйти из OAuth' : 'Disconnect OAuth' : 'OAuth'}</button>}
          <button className={button} disabled={busy} onClick={() => void action(async () => { setTools(await api(`/api/servers/${item.id}/tools`)); setToolsServer(item.id); })}>{ru ? 'Инструменты' : 'Tools'}</button>
          <button className={button} onClick={() => toggle(item.id, false)}>{ru ? 'Убрать у агента' : 'Remove from agent'}</button>
        </div>
      </article>)}
      {servers.some(item => !settings.mcpIds.includes(item.id)) && <details className={card}><summary>{ru ? 'Создать копию существующего подключения' : 'Copy an existing connection'}</summary>{servers.filter(item => !settings.mcpIds.includes(item.id)).map(item => <button key={item.id} className={`${button} mr-2`} disabled={busy} onClick={() => void action(async () => { const copy = { ...serverStatusToForm(item), name: `${item.name} (copy)`, auto_start: false }; const updated = await api<ProjectStatus>(`/api/projects/${projectID}/servers`, { method: 'POST', body: JSON.stringify(copy) }); const created = updated.servers.filter(candidate => candidate.name === copy.name && !servers.some(previous => previous.id === candidate.id)).at(-1); if (!created) throw new Error('Could not identify the new server'); onChange({ mcpIds: [...settings.mcpIds, created.id] }); setServers(updated.servers); })}>{item.name}</button>)}</details>}
      {!selectedServers.length && <p className="text-sm text-muted-foreground">{ru ? 'У агента пока нет MCP-серверов.' : 'This agent has no MCP servers yet.'}</p>}
    </>}
    <Dialog open={library} onOpenChange={open => { setLibrary(open); if (!open) void action(() => load()); }}><DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-5xl"><DialogHeader><DialogTitle>{section === 'skillIds' ? 'Skills' : 'CLI'}</DialogTitle><DialogDescription>{ru ? 'Общий каталог пакетов. Доступ агенту выбирается в его настройках.' : 'Shared package library. Agent access is selected in its settings.'}</DialogDescription></DialogHeader>{section === 'skillIds' ? <SkillsView language={language} /> : <CLIView language={language} />}</DialogContent></Dialog>
    <Dialog open={editor} onOpenChange={open => { if (!busy && !addingCatalogItemId) setEditor(open); }}>
      <MCPServerDialog labels={dictionaries[language].labels} messages={dictionaries[language].messages}
        serverForm={server} updateServerForm={(key, value) => setServer(current => ({ ...current, [key]: value }))}
        editingServerId={editing ?? null} addingServer={busy} addServer={saveServer} error={error}
        installed={<InstalledMCPServers labels={dictionaries[language].labels} messages={dictionaries[language].messages}
          selectedProject={mcpProject ?? { project_id: projectID, name: '', root_path: '' }}
          catalogItems={catalogItems} installedPackages={installedPackages} addingCatalogItemId={addingCatalogItemId}
          onPerformCatalogInstall={installForAgent} onActionError={message => setError(message ?? '')}
          onAttachExisting={async item => mcpProject ? attachInstalled(item, mcpProject) : false}
          onClose={() => setEditor(false)} addLabel={ru ? 'Добавить агенту' : 'Add to agent'} />}
        authentication={<div className={card}>
          <label className="block text-sm">
            {ru ? 'Авторизация' : 'Authentication'}
            <select className={field} value={server.auth_type}
                    onChange={event => setServer(current => ({ ...current, auth_type: event.target.value === 'oauth2' ? 'oauth2' : 'none' }))}>
              <option value="none">{ru ? 'Без OAuth' : 'No OAuth'}</option>
              <option value="oauth2">OAuth 2.0</option>
            </select>
          </label>
          {server.auth_type === 'oauth2' && <>
            {([
              ['oauth_provider', 'Provider'],
              ['oauth_authorize_url', 'Authorize URL'],
              ['oauth_token_url', 'Token URL'],
              ['oauth_refresh_url', 'Refresh URL'],
              ['oauth_client_id', 'Client ID'],
              ['oauth_client_secret', 'Client secret'],
            ] as const).map(([key, label]) => <label key={key} className="block text-sm">
              {label}
              <input className={field} type={key === 'oauth_client_secret' ? 'password' : 'text'} value={server[key]}
                     onChange={event => setServer(current => ({ ...current, [key]: event.target.value }))} />
            </label>)}
            <label className="block text-sm">
              Scopes
              <input className={field} defaultValue={server.oauth_scopes.join(' ')}
                     onChange={event => setServer(current => ({ ...current, oauth_scopes: event.target.value.split(/\s+/).filter(Boolean) }))} />
            </label>
          </>}
        </div>}
      />
    </Dialog>
    <Dialog open={toolsServer != null} onOpenChange={open => { if (!open) setToolsServer(undefined); }}><DialogContent className="max-h-[85vh] overflow-auto sm:max-w-3xl"><DialogHeader><DialogTitle>{ru ? 'Инструменты MCP' : 'MCP tools'}</DialogTitle><DialogDescription>{ru ? 'Разрешённые инструменты этого подключения' : 'Allowed tools for this connection'}</DialogDescription></DialogHeader>{tools.map(tool => <label key={tool.name} className="flex gap-3 rounded-xl border p-3"><input type="checkbox" checked={tool.enabled} disabled={busy} onChange={event => { const next = tools.map(item => item.name === tool.name ? { ...item, enabled: event.target.checked } : item); void action(async () => { setTools(await api(`/api/servers/${toolsServer}/tools`, { method: 'PUT', body: JSON.stringify({ disabled_tools: next.filter(item => !item.enabled).map(item => item.name) }) })); }); }} /><span><b>{tool.name}</b><span className="block text-sm text-muted-foreground">{tool.description}</span></span></label>)}</DialogContent></Dialog>

  </div>;
}

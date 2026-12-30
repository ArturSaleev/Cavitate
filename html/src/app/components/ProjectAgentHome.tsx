import {AgentPacks} from './AgentPacks';
import { useEffect, useId, useState, type FormEvent } from 'react';
import type { ExportedMessageRepository } from '@assistant-ui/react';
import type { Language } from '../i18n';
import type { ProjectStatus } from '../types';
import { apiRequest } from '../utils/api';
import { agentProjectRequest, normalizeWorkspace } from '../hooks/useProjectWorkspace';
import { emptyAgentSettings, readChatStorage, type ChatWorkspace } from './AgentChatTree';
import { ProjectChatView } from './CavitateView';
import { ProjectTransfer } from './ProjectTransfer';
import { ChevronDown, Plus } from 'lucide-react';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from './ui/dialog';
import { TooltipIconButton } from './ui/tooltip-icon-button';
import { DropdownMenu, DropdownMenuTrigger, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem } from './ui/dropdown-menu';

type TemplateOption = { filename: string; name: string };
type WorkspaceResponse = { state: ChatWorkspace; version: number; imported: boolean };
const button = 'rounded-xl border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'rounded-xl border border-border bg-background px-3 py-2 text-sm';

export function CavitateView({ language, view, openConnections, workspaceKey }: {
  language: Language;
  view: 'chat' | 'connections';
  openConnections: () => void;
  workspaceKey: string;
}) {
  const ru = language === 'ru';
  const [agentTitleSlot, setAgentTitleSlot] = useState<HTMLDivElement | null>(null);
  const [projects, setProjects] = useState<ProjectStatus[]>([]);
  const [selected, setSelected] = useState(() => {
    try { return Number(localStorage.getItem(`cavitate:active-project:${workspaceKey}`)) || 0; } catch { return 0; }
  });
  const [loaded, setLoaded] = useState<{ projectID: number; data: WorkspaceResponse }>();
  const [error, setError] = useState('');
  const [transferStatus, setTransferStatus] = useState({message: '', error: false});
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [creationError, setCreationError] = useState('');
  const nameID = useId();
  const templateID = useId();
  const fileID = useId();
  const [templates, setTemplates] = useState<TemplateOption[]>([]);
  const [template, setTemplate] = useState('');
  const [templateFile, setTemplateFile] = useState<File>();
  const [templateError, setTemplateError] = useState('');
  const [busy, setBusy] = useState(false);
  const [ready, setReady] = useState(false);
  const [reload, setReload] = useState(0);
  const legacyKey = `cavitate:chat-workspace:v1:${workspaceKey}`;
  const legacy = readChatStorage<ChatWorkspace>(legacyKey);
  const project = projects.find((item) => item.project_id === selected) ?? projects[0];

  useEffect(() => {
    const controller = new AbortController();
    apiRequest<ProjectStatus[]>('/api/projects', String, { signal: controller.signal })
      .then((items) => { setProjects(items); setReady(true); })
      .catch((cause) => { if (!controller.signal.aborted) { setError(cause.message); setReady(true); } });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!project) return;
    const controller = new AbortController();
    setError('');
    agentProjectRequest<WorkspaceResponse>(project.project_id, '/workspace', { signal: controller.signal })
      .then(data => {
        if (!controller.signal.aborted) {
          setLoaded({ projectID: project.project_id, data: { ...data, state: normalizeWorkspace(data.state) } });
        }
      })
      .catch((cause) => { if (!controller.signal.aborted) setError(cause.message); });
    try { localStorage.setItem(`cavitate:active-project:${workspaceKey}`, String(project.project_id)); } catch {}
    return () => controller.abort();
  }, [project?.project_id, reload]);

  const showCreate = creating;
  function changeCreateOpen(open: boolean) {
    if (busy) return;
    setCreating(open);
    setCreationError('');
    if (!open) { setName(''); setTemplate(''); setTemplateFile(undefined); }
  }
  useEffect(() => {
    if (!showCreate || view !== 'chat') return;
    const controller = new AbortController();
    setTemplateError('');
    void apiRequest<TemplateOption[]>('/api/project-templates', String, { signal: controller.signal })
      .then(items => { if (!controller.signal.aborted) setTemplates(items); })
      .catch(cause => { if (!controller.signal.aborted) setTemplateError(cause.message); });
    return () => controller.abort();
  }, [showCreate, view]);

  const initialAgent = loaded?.data.state.agents[0];
  const canImport = loaded?.projectID === project?.project_id && !loaded?.data.imported &&
    loaded?.data.state.agents.length === 1 && initialAgent?.chats.length === 1 &&
    !initialAgent.chats[0].title && !initialAgent.chats[0].model &&
    !initialAgent.settings.skillIds.length && !initialAgent.settings.cliIds.length &&
    !initialAgent.settings.mcpIds.length && !initialAgent.settings.ragIds.length &&
    !initialAgent.settings.fileFolderIds?.length &&
    !initialAgent.settings.soul && initialAgent.settings.prompt === (project?.prompt ?? '');

  async function createProject(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !name.trim() || (template === 'file' && !templateFile)) return;
    setBusy(true); setCreationError('');
    try {
      let templateData: unknown;
      if (template === 'file') {
        if (!templateFile || templateFile.size > 256 * 1024) {
          throw new Error(ru ? 'Выберите файл JSON размером до 256 КБ.' : 'Choose a JSON file up to 256 KiB.');
        }
        try {
          templateData = JSON.parse(await templateFile.text());
        } catch {
          throw new Error(ru ? 'Не удалось прочитать JSON шаблона.' : 'Could not read the template JSON.');
        }
      }
      const saved = await apiRequest<{ id: number }>('/api/projects', String, {
        method: 'POST', body: JSON.stringify({
          name: name.trim(),
          ...(template === 'file' ? { template: templateData } : template ? { template_file: template } : {}),
        }),
      });
      const items = await apiRequest<ProjectStatus[]>('/api/projects', String);
      setProjects(items); setSelected(saved.id); setName(''); setTemplate(''); setTemplateFile(undefined); setCreating(false);
    } catch (cause) { setCreationError((cause as Error).message); }
    finally { setBusy(false); }
  }

  async function deleteProject(projectID: number) {
    await apiRequest(`/api/projects/${projectID}`, String, { method: 'DELETE' });
    const remaining = projects.filter(item => item.project_id !== projectID);
    const next = remaining.find(item => item.project_id === selected) ?? remaining[0];
    setProjects(remaining);
    setSelected(next?.project_id ?? 0);
    setLoaded(current => current?.projectID === projectID ? undefined : current);
    try {
      const key = `cavitate:active-project:${workspaceKey}`;
      if (next) localStorage.setItem(key, String(next.project_id));
      else localStorage.removeItem(key);
    } catch {}
  }

  async function importBrowser() {
    if (!project || !loaded || !legacy?.agents?.length) return;
    setBusy(true); setError('');
    try {
      const main = legacy.agents.find((agent) => !agent.parentId) ?? legacy.agents[0];
      const state: ChatWorkspace = {
        ...legacy, links: legacy.links ?? [],
        agents: legacy.agents.map((agent) => ({
          ...agent, role: agent.id === main.id ? 'main' : 'subagent',
          parentId: agent.id === main.id ? undefined : agent.parentId || main.id,
          settings: { ...emptyAgentSettings(), ...agent.settings },
        })),
      };
      const histories: Record<string, ExportedMessageRepository> = {};
      for (const agent of state.agents) for (const chat of agent.chats) {
        const history = readChatStorage<ExportedMessageRepository>(`${legacyKey}:history:${chat.id}`);
        if (history?.messages?.length) histories[chat.id] = history;
      }
      await agentProjectRequest(project.project_id, '/import-browser', {
        method: 'POST', body: JSON.stringify({ state, histories, source: workspaceKey, version: loaded.data.version }),
      });
      setLoaded(undefined); setReload((value) => value + 1);
    } catch (cause) { setError((cause as Error).message); }
    finally { setBusy(false); }
  }

  if (view === 'connections') return <ProjectChatView language={language} view={view} openConnections={openConnections} workspaceKey={workspaceKey} />;

  return <Dialog open={showCreate} onOpenChange={changeCreateOpen}><div className="flex min-h-0 flex-1 flex-col">
    <header className="grid shrink-0 grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-2 border-b border-border px-3 py-3 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] md:px-4">
      <div ref={setAgentTitleSlot} className="min-w-0 text-left" />
      <div className="flex min-w-0 justify-center">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button type="button" disabled={!projects.length}
              aria-label={`${ru ? 'Выбор проекта' : 'Select project'}: ${project?.name ?? (ru ? 'Нет проектов' : 'No projects')}`}
              className="inline-flex min-w-0 max-w-full items-center justify-center gap-1 rounded-xl px-2 py-2 text-sm font-semibold hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50 md:gap-2 md:px-3 md:text-base">
              <span className="truncate">{project?.name ?? (ru ? 'Нет проектов' : 'No projects')}</span>
              <ChevronDown className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="center" className="w-72 max-w-[calc(100vw-2rem)]">
            <DropdownMenuRadioGroup value={String(project?.project_id ?? '')} onValueChange={value => setSelected(Number(value))}>
              {projects.map(item => <DropdownMenuRadioItem key={item.project_id} value={String(item.project_id)} className="cursor-pointer">
                <span className="truncate" title={item.name}>{item.name}</span>
              </DropdownMenuRadioItem>)}
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <div className="flex items-center justify-end gap-1 md:gap-2">
        <DialogTrigger asChild>
          <TooltipIconButton label={ru ? 'Добавить проект' : 'Add project'}>
            <Plus aria-hidden="true" />
          </TooltipIconButton>
        </DialogTrigger>
        <AgentPacks project={project?.project_id ?? 0} ru={ru} refresh={async id => {
          const items = await apiRequest<ProjectStatus[]>('/api/projects', String);
          setProjects(items); setSelected(id); setLoaded(undefined); setReload(value => value + 1);
        }}/>
        <ProjectTransfer projectID={project?.project_id} projectName={project?.name} ru={ru}
          onStatus={(message, error) => setTransferStatus({message, error})} onImported={async id => {
          const items = await apiRequest<ProjectStatus[]>('/api/projects', String);
          setProjects(items); setSelected(id); setCreating(false); setLoaded(undefined);
        }}/>
      </div>
    </header>
    {transferStatus.message && <p role={transferStatus.error ? 'alert' : 'status'} className={`px-4 py-2 text-sm ${transferStatus.error ? 'text-destructive' : 'text-muted-foreground'}`}>{transferStatus.message}</p>}
    {project && legacy?.agents?.length && canImport && <div className="border-b border-border px-4 py-2">
      <button className={button} disabled={busy} onClick={() => void importBrowser()}>{ru ? 'Перенести прежние чаты' : 'Import browser chats'}</button>
    </div>}
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{ru ? 'Новый проект' : 'New project'}</DialogTitle>
        <DialogDescription>{ru ? 'Укажите название и при необходимости выберите шаблон. Основной агент появится автоматически.' : 'Enter a name and optionally select a template. The Main Agent will be created automatically.'}</DialogDescription>
      </DialogHeader>
      <form className="space-y-4" onSubmit={createProject} aria-busy={busy}>
        <div className="grid gap-2 text-sm">
          <label htmlFor={nameID}>{ru ? 'Название проекта' : 'Project name'}</label>
          <input id={nameID} className={`${field} w-full`} required disabled={busy}
            placeholder={ru ? 'Название проекта' : 'Project name'} value={name} maxLength={120} onChange={event => setName(event.target.value)} />
        </div>
        <div className="grid gap-2 text-sm">
          <label htmlFor={templateID}>{ru ? 'Шаблон проекта' : 'Project template'}</label>
          <select id={templateID} className={`${field} w-full`} value={template} disabled={busy}
            onChange={event => { setTemplate(event.target.value); setTemplateFile(undefined); setCreationError(''); }}>
            <option value="">{ru ? 'Пустой проект' : 'Empty project'}</option>
            {templates.map(item => <option key={item.filename} value={item.filename}>{item.name}</option>)}
            <option value="file">{ru ? 'Загрузить шаблон JSON' : 'Load a JSON template'}</option>
          </select>
        </div>
        {template === 'file' && <div className="grid gap-2 text-sm">
          <label htmlFor={fileID}>{ru ? 'Файл шаблона' : 'Template file'}</label>
          <input id={fileID} type="file" accept=".json,application/json" className={`${field} w-full`} disabled={busy}
            onChange={event => setTemplateFile(event.target.files?.[0])} />
        </div>}
        {templateError && <p role="alert" className="text-sm text-destructive">{templateError}</p>}
        {creationError && <p role="alert" className="text-sm text-destructive">{creationError}</p>}
        <DialogFooter>
          <button type="button" className={button} disabled={busy} onClick={() => changeCreateOpen(false)}>{ru ? 'Отмена' : 'Cancel'}</button>
          <button type="submit" className="rounded-xl bg-brand-solid px-4 py-2 text-sm text-white disabled:opacity-50"
            disabled={busy || !name.trim() || (template === 'file' && !templateFile)}>
            {busy ? (ru ? 'Создание…' : 'Creating…') : (ru ? 'Создать проект' : 'Create project')}
          </button>
        </DialogFooter>
      </form>
    </DialogContent>
    {error && <p role="alert" className="px-4 py-2 text-sm text-destructive">{error}</p>}
    {project && loaded?.projectID === project.project_id
      ? <ProjectChatView key={`${project.project_id}:${reload}`} project={project} initialWorkspace={loaded.data.state} initialVersion={loaded.data.version}
          language={language} view="chat" workspaceKey={workspaceKey} openConnections={openConnections}
          agentTitleSlot={agentTitleSlot} onDeleteProject={deleteProject}
          reloadProject={() => { setLoaded(undefined); setReload((value) => value + 1); }} />
      : <div className="grid min-h-0 flex-1 place-content-center p-6 text-sm text-muted-foreground">{project
          ? ru ? 'Загрузка проекта…' : 'Loading project…'
          : <div className="grid justify-items-center gap-3">
            <p>{ready ? (ru ? 'Создайте проект. Основной агент появится автоматически.' : 'Create a project. Its Main Agent will be created automatically.') : (ru ? 'Загрузка проектов…' : 'Loading projects…')}</p>
            {ready && <DialogTrigger asChild><button className={button}>{ru ? 'Создать проект' : 'Create project'}</button></DialogTrigger>}
          </div>}</div>}
  </div></Dialog>;
}

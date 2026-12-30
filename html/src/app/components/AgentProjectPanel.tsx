import {AgentModelSettings} from './AgentModelSettings';
import '../../styles/react-flow.css';
import {useEffect, useId, useMemo, useState} from 'react';
import {
    applyEdgeChanges,
    applyNodeChanges,
    Background,
    Controls,
    ReactFlow,
    type Connection,
    type Edge,
    type Node
} from '@xyflow/react';
import {
    Blocks, Bot, BookOpen, Brain, CalendarClock, FileText, FolderTree, Heart, PanelRightClose, PanelRightOpen, Pencil, Plug, Puzzle, Terminal, UserPlus, Workflow
} from 'lucide-react';
import '@xyflow/react/dist/style.css';
import * as SettingsTabs from '@radix-ui/react-tabs';
import type {Language} from '../i18n';
import {agentActivityColors, agentActivityLabel, agentActivitySummary, useAgentActivity} from './AgentActivity';
import {ExpandableCanvas} from './ExpandableCanvas';
import {AgentTransfer} from './AgentTransfer';
import {AgentHistoryPanel, useAgentHistory} from './AgentHistoryPanel';
import {TooltipIconButton} from './ui/tooltip-icon-button';
import {AgentUsagePanel} from './AgentUsagePanel';
import type {ProjectStatus} from '../types';
import {AgentWorkflowPlugins} from './WorkflowPlugins';
import {AgentResourceSettings} from './AgentResourceSettings';
import {AgentKnowledgePanel} from './AgentKnowledgePanel';
import {emptyAgentSettings, type AgentSettings, type ChatAgent, type ChatWorkspace} from './AgentChatTree';

import {AgentWorkflowPanel} from './AgentWorkflowPanel';
import {ProjectDeletion} from './ProjectDeletion';
import { AgentMemoryPanel } from './AgentMemoryPanel';
import {ProjectFileFolders} from './ProjectFileFolders';
import {AgentExecutionSettings} from './AgentExecutionSettings';
import {AgentSchedulePanel} from './AgentSchedulePanel';
import { AgentSoulPanel } from './AgentSoulPanel';
import {Tooltip, TooltipContent, TooltipTrigger} from "./ui/tooltip";

const button = 'rounded-xl border border-border bg-card px-3 py-2 text-sm hover:bg-accent';
const iconButton = 'inline-flex size-10 items-center justify-center rounded-xl border border-border bg-card text-sm hover:bg-accent';
const settingsPanelStorageKey = 'cavitate:settings-panel-open';
const field = 'w-full rounded-xl border border-border bg-background px-3 py-2 text-sm';

export function AgentProjectPanel({language, project, workspace, agent, onChange, onSelect, onAddSubagent, onCreateAgent, onEditAgent, onDeleteProject}: {
    language: Language;
    project: ProjectStatus;
    workspace: ChatWorkspace;
    agent: ChatAgent;
    onChange: (update: (current: ChatWorkspace) => ChatWorkspace) => void;
    onSelect: (id: string) => void;
    onAddSubagent: (name: string, parentId: string, apiAlias?: string, settings?: AgentSettings) => void;
    onCreateAgent: (parentId: string) => void;
    onEditAgent: (agentId: string) => void;
    onDeleteProject?: (projectID: number) => Promise<void>;
}) {
    const ru = language === 'ru';
    const [settingsPanelOpen, setSettingsPanelOpen] = useState(() => {
        try { return localStorage.getItem(settingsPanelStorageKey) !== 'false'; }
        catch { return true; }
    });
    useEffect(() => {
        try { localStorage.setItem(settingsPanelStorageKey, String(settingsPanelOpen)); } catch {}
    }, [settingsPanelOpen]);
    const settingsPanelID = useId();
    const [projectMode, setProjectMode] = useState<'agents' | 'workflows'>('agents');
    const [tab, setTab] = useState<'project' | 'settings' | 'history'>('project');
    const activity = useAgentActivity(project.project_id, tab === 'project' && projectMode === 'agents');
    const runsByAgent = useMemo(() => new Map(activity?.runs?.map(run => [run.agentId, run])), [activity?.runs]);
    const selectedRun = runsByAgent.get(agent.id);
    const history = useAgentHistory(project.project_id, agent.id, selectedRun?.run_id, selectedRun?.status, tab === 'history');
    const historyLabel = ru ? 'История' : 'History';
    const [section, setSection] = useState<'model' | 'prompt' | 'soul' | 'skillIds' | 'cliIds' | 'mcpIds' | 'plugins' | 'ragIds' | 'files' | 'memory' | 'schedule'>('prompt');
    const settings = agent.settings ?? emptyAgentSettings();
    const folderAssignment = {
        agentName: agent.name,
        ids: settings.fileFolderIds ?? [],
        onChange: (fileFolderIds: string[]) => changeSettings({fileFolderIds}),
    };
    const panels = [
        ['model', ru ? 'Модель агента' : 'Agent model', Bot],
        ['prompt', 'Prompt', FileText],
        ['soul', 'Soul', Heart],
        ['skillIds', 'Skills', Puzzle],
        ['cliIds', 'CLI', Terminal],
        ['mcpIds', 'MCP', Plug],
        ['plugins', ru ? 'Плагины' : 'Plugins', Blocks],
        ['ragIds', ru ? 'База знаний' : 'Knowledge Base', BookOpen],
        ['files', ru ? 'Файлы' : 'Files', FolderTree],
        ['memory', ru ? 'Память' : 'Memory', Brain],
        ['schedule', ru ? 'Расписание' : 'Schedules', CalendarClock],
    ] as const;

    function changeSettings(changes: Partial<AgentSettings>) {
        onChange((current) => ({
            ...current,
            agents: current.agents.map((item) => item.id === agent.id ? {
                ...item,
                settings: {...emptyAgentSettings(), ...item.settings, ...changes}
            } : item),
        }));
    }

    const graphNodes = useMemo(() => workspace.agents.map((item, index) => {
        let depth = 0;
        let parent = item.parentId;
        while (parent) {
            depth++;
            parent = workspace.agents.find((candidate) => candidate.id === parent)?.parentId;
        }
        return {
            id: item.id, type: 'default',
            position: item.position ?? {x: depth * 270, y: index * 125},
            data: {label: `${item.role === 'main' ? '★ ' : ''}${item.name}`},
            selected: item.id === agent.id,
            style: {
                borderRadius: 14,
                borderWidth: 2,
                width: 210,
                background: 'var(--card)',
                color: 'var(--foreground)'
            },
        };
    }), [workspace.agents, agent.id]);
    const [nodes, setNodes] = useState<Node[]>(graphNodes);
    useEffect(() => {
        setNodes(graphNodes);
    }, [graphNodes]);
    const displayNodes = useMemo(() => nodes.map(node => {
        const selected = node.id === agent.id;
        const selection = {selected, className: selected ? 'agent-node-selected' : undefined};
        if (!activity?.runs) return {...node, ...selection};
        const run = runsByAgent.get(node.id);
        const status = run?.status;
        const label = run?.source === 'image' && status === 'running'
            ? (ru ? 'Генерирует изображение' : 'Generating image')
            : agentActivityLabel(status, ru);
        return {
            ...node,
            ...selection,
            ariaLabel: `${node.data.label} · ${label}${selected ? (ru ? ' · Выбран' : ' · Selected') : ''}`,
            data: {label: <>
                <div className="break-words font-medium">{String(node.data.label)}</div>
                <div className="mt-1 flex items-center justify-center gap-1.5 text-xs text-muted-foreground">
                    <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${status ? agentActivityColors[status] : 'bg-muted-foreground'}`}/>
                    {label}
                </div>
            </>},
        };
    }), [nodes, activity?.runs, runsByAgent, ru, agent.id]);
    const graphEdges = useMemo(() => [
        ...workspace.agents.filter((item) => item.parentId).map((item) => ({
            id: `parent-${item.id}`, source: item.parentId!, target: item.id,
            label: ru ? 'Субагент' : 'Subagent', deletable: false,
        })),
        ...(workspace.links ?? []).map((link) => ({id: `link-${link.source}-${link.target}`, ...link})),
    ], [workspace.agents, workspace.links, ru]);
    const [edges, setEdges] = useState<Edge[]>(graphEdges);
    useEffect(() => {
        setEdges(graphEdges);
    }, [graphEdges]);

    const displayEdges = useMemo(() => edges.map(edge => {
        const running = runsByAgent.get(edge.target)?.status === 'running';
        return {
            ...edge,
            animated: running,
            className: running ? 'agent-edge-running' : undefined,
            style: running ? {stroke: '#3b82f6', strokeWidth: 2} : undefined,
        };
    }), [edges, runsByAgent]);

    function connect(link: Connection) {
        if (!link.source || !link.target || link.source === link.target) return;
        onChange((current) => ({
            ...current,
            links: (current.links ?? []).some((item) => item.source === link.source && item.target === link.target)
                ? current.links : [...(current.links ?? []), {source: link.source, target: link.target}],
        }));
    }

    return <div className="flex min-h-0 flex-1 flex-col">
        <div className="flex shrink-0 items-end gap-2 border-b border-border px-4 pt-3">
            <div role="tablist" className="flex min-w-0 flex-1 gap-2">
            {(['project', 'settings', 'history'] as const).map((value) => <button key={value} role="tab"
                                                                       aria-selected={tab === value}
                                                                       aria-label={value === 'history' ? `${historyLabel} · ${history.total ?? '–'}` : undefined}
                                                                       title={value === 'history' ? historyLabel : undefined}
                                                                       onClick={() => setTab(value)}
                                                                       className={`border-b-2 px-4 py-2 text-sm ${tab === value ? 'border-current font-semibold' : 'border-transparent text-muted-foreground'}`}>
                {value === 'history'
                    ? <span className="inline-flex items-center gap-2">
                        {historyLabel}
                        <span className="inline-flex h-6 min-w-6 items-center justify-center rounded-full border border-border bg-muted px-1.5 text-xs font-semibold tabular-nums">
                            {history.total ?? '–'}
                        </span>
                    </span>
                    : value === 'project' ? 'Project' : (ru ? 'Настройки' : 'Settings')}
            </button>)}
            </div>
            {tab === 'settings' && <TooltipIconButton className="mb-1 size-9 rounded-lg"
                label={settingsPanelOpen ? (ru ? 'Скрыть панель настроек' : 'Hide settings panel') : (ru ? 'Показать панель настроек' : 'Show settings panel')}
                aria-expanded={settingsPanelOpen} aria-controls={settingsPanelID}
                onClick={() => setSettingsPanelOpen(open => !open)}>
                {settingsPanelOpen ? <PanelRightClose aria-hidden="true"/> : <PanelRightOpen aria-hidden="true"/>}
            </TooltipIconButton>}
        </div>
        {tab === 'history' ? <div role="tabpanel" className="min-h-0 flex-1 overflow-y-auto p-4 sm:p-6">
            <AgentHistoryPanel key={agent.id} projectID={project.project_id} history={history} ru={ru}/>
        </div> : tab === 'project' ? <div role="tabpanel" className="flex min-h-0 flex-1 flex-col">
            <div className="flex gap-2 border-b border-border px-4 py-2">
                <Tooltip key={Math.random()}>
                    <TooltipTrigger asChild>
                        <button className={button}
                                aria-pressed={projectMode === 'agents'}
                                aria-label={ru ? 'Агенты' : 'Agents'}
                                onClick={() => setProjectMode('agents')}>
                            <Bot />
                        </button>
                    </TooltipTrigger>
                    <TooltipContent side="top" sideOffset={10}>
                        {ru ? 'Агенты' : 'Agents'}
                    </TooltipContent>
                </Tooltip>

                <Tooltip key={Math.random()}>
                    <TooltipTrigger asChild>
                        <button className={button}
                                aria-pressed={projectMode === 'workflows'}
                                aria-label={ru ? 'Сценарии' : 'Workflows'}
                                onClick={() => setProjectMode('workflows')}>
                            <Workflow />
                        </button>
                    </TooltipTrigger>
                    <TooltipContent side="top" sideOffset={10}>
                        {ru ? 'Сценарии' : 'Workflows'}
                    </TooltipContent>
                </Tooltip>

            </div>

            {projectMode === 'workflows' ?
                <AgentWorkflowPanel key={agent.id} projectID={project.project_id} owner={agent}
                                    agents={workspace.agents} language={language}/> : <ExpandableCanvas ru={ru} className="flex min-h-0 flex-1 flex-col">{toggle => <>

            <div className="flex flex-wrap items-center gap-2 px-4 py-3">
                <span role="status" className="mr-auto text-sm text-muted-foreground">
                    {selectedRun ? agentActivitySummary(selectedRun, ru) : activity?.runs ? agentActivityLabel(undefined, ru) : ''}
                </span>
                {/*{selectedRun && <button className={button} onClick={() => setTab('history')}>*/}
                {/*    {ru ? 'История запусков' : 'Run history'}*/}
                {/*</button>}*/}
                <AgentTransfer agent={agent} canImport={workspace.agents.length < 128} ru={ru}
                               onImport={(name, settings) => onAddSubagent(name, agent.id, undefined, settings)}/>
                <Tooltip>
                    <TooltipTrigger asChild>
                        <button type="button" className={iconButton}
                                aria-label={ru ? 'Редактировать агента' : 'Edit agent'} onClick={() => onEditAgent(agent.id)}>
                            <Pencil className="size-5" aria-hidden="true"/>
                        </button>
                    </TooltipTrigger>
                    <TooltipContent side="top" sideOffset={10}>{ru ? 'Редактировать агента' : 'Edit agent'}</TooltipContent>
                </Tooltip>
                <Tooltip>
                    <TooltipTrigger asChild>
                        <button type="button" className={iconButton}
                                aria-label={ru ? 'Добавить субагента' : 'Add subagent'} onClick={() => onCreateAgent(agent.id)}>
                            <UserPlus className="size-5" aria-hidden="true"/>
                        </button>
                    </TooltipTrigger>
                    <TooltipContent side="top" sideOffset={10}>{ru ? 'Добавить субагента' : 'Add subagent'}</TooltipContent>
                </Tooltip>
                {toggle}
            </div>
            {activity?.error && <p role="alert" className="px-4 pb-2 text-sm text-destructive">
                {ru ? 'Не удалось обновить статусы агентов.' : 'Could not refresh agent statuses.'}
            </p>}
            <div className="min-h-64 flex-1">
                <ReactFlow className="cavitate-flow cavitate-agent-flow" nodes={displayNodes} edges={displayEdges}
                           onEdgesChange={(changes) => setEdges((current) => applyEdgeChanges(changes, current))}
                           onNodesChange={(changes) => setNodes((current) => applyNodeChanges(changes, current))}
                           fitView onConnect={connect} deleteKeyCode={['Backspace', 'Delete']}
                           onNodeClick={(_, node) => onSelect(node.id)}
                           onNodeDragStop={(_, node) => onChange((current) => ({
                               ...current,
                               agents: current.agents.map((item) => item.id === node.id ? {
                                   ...item,
                                   position: node.position
                               } : item),
                           }))}
                           onEdgesDelete={(deleted) => onChange((current) => ({
                               ...current,
                               links: (current.links ?? []).filter((link) => !deleted.some((edge) => edge.id === `link-${link.source}-${link.target}`)),
                           }))}
                           nodesDraggable nodesConnectable nodesFocusable>
                    <Background/><Controls showInteractive={false}/>
                </ReactFlow>
            </div>
            </>}</ExpandableCanvas>}
        </div> : <div role="tabpanel" className="flex min-h-0 flex-1">
            <SettingsTabs.Root value={section} onValueChange={value => setSection(value as typeof section)} orientation="vertical"
                className="flex min-h-0 min-w-0 flex-1">
                <SettingsTabs.List aria-label={ru ? 'Разделы настроек агента' : 'Agent settings sections'}
                    className="flex w-16 shrink-0 flex-col items-center gap-1 overflow-y-auto border-r border-border bg-muted/20 py-3">
                    {panels.map(([value, label, Icon]) => <SettingsTabs.Trigger key={value} value={value} asChild>
                        <TooltipIconButton label={label} side="right"
                            className="data-[state=active]:border-brand-solid data-[state=active]:bg-accent data-[state=active]:text-foreground">
                            <Icon aria-hidden="true" />
                        </TooltipIconButton>
                    </SettingsTabs.Trigger>)}
                </SettingsTabs.List>
                <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto lg:flex-row lg:overflow-hidden">
                    <SettingsTabs.Content value={section} className="min-w-0 flex-1 space-y-5 p-4 outline-none sm:p-6 lg:overflow-y-auto">
                        <h2 className="text-lg font-semibold">{panels.find(([value]) => value === section)?.[1]}</h2>
                {section === 'model' ?
                    <AgentModelSettings key={agent.id} projectID={project.project_id} agent={agent} ru={ru} onSave={(apiConnection, apiModel, images) => changeSettings({apiConnection, apiModel, images})}/> :
                    section === 'prompt' ?
                    <AgentPrompt key={agent.id} prompt={settings.prompt} ru={ru}
                                 onSave={prompt => changeSettings({prompt})}/> :
                    section === 'soul' ?
                    <AgentSoulPanel key={agent.id} soul={settings.soul ?? ''} ru={ru}
                                    onSave={soul => changeSettings({soul})}/> :
                    section === 'memory' ?
                    <AgentMemoryPanel key={agent.id} projectID={project.project_id} agentID={agent.id} ru={ru}
                                      suggestions={!!settings.memorySuggestions}
                                      onSuggestions={memorySuggestions => changeSettings({memorySuggestions})}/> :
                    section === 'schedule' ?
                    <AgentSchedulePanel key={`${project.project_id}:${agent.id}`} projectID={project.project_id} agentID={agent.id} ru={ru}/> :
                    section === 'files' ?
                    <ProjectFileFolders key={`${project.project_id}:${agent.id}`} projectID={project.project_id} ru={ru}
                                        assignment={folderAssignment} assignedFolderIDs={workspace.agents.flatMap(item => item.settings?.fileFolderIds ?? [])}/> :
                    section === 'plugins' ?
                    <AgentWorkflowPlugins key={`${project.project_id}:${agent.id}`} projectID={project.project_id} agentID={agent.id} language={language}/> :
                    section === 'ragIds' ?
                    <AgentKnowledgePanel key={agent.id} project={project} language={language}
                                         collectionIDs={settings.ragIds}
                                         onChange={ragIds => changeSettings({ragIds})}/> :
                    <AgentResourceSettings key={`${project.project_id}:${agent.id}:${section}`} language={language}
                                           projectID={project.project_id}
                                           section={section} settings={settings} onChange={changeSettings}/>}
                    </SettingsTabs.Content>
            <aside id={settingsPanelID} hidden={!settingsPanelOpen} aria-label={ru ? 'Параметры агента' : 'Agent controls'}
                className="shrink-0 space-y-4 border-t border-border bg-muted/20 p-4 lg:w-80 lg:overflow-y-auto lg:border-t-0 lg:border-l">
                {(!settings.apiConnection || !settings.apiModel) && <p role="status" className="rounded-xl border border-warning p-3 text-sm">{ru ? 'Модель агента не настроена. Telegram и поручения требуют подключения и модели.' : 'Agent model is not configured. Telegram and delegations require a connection and model.'}<button type="button" className="mt-2 block underline" onClick={() => setSection('model')}>{ru ? 'Настроить модель' : 'Configure model'}</button></p>}
                <AgentExecutionSettings key={`execution:${project.project_id}:${agent.id}`} projectID={project.project_id} agentID={agent.id}
                    settings={settings} ru={ru} onChange={changeSettings}/>
                <AgentUsagePanel key={`usage:${project.project_id}:${agent.id}`} projectID={project.project_id} agent={agent} language={language} children={workspace.agents.filter(item => item.parentId === agent.id)}
                    onRecordRESTChats={recordRESTChats => changeSettings({recordRESTChats})}
                    onEditAgent={() => onEditAgent(agent.id)}/>
                {agent.role === 'main' && onDeleteProject && <ProjectDeletion project={project} ru={ru} onDelete={onDeleteProject}/>}
            </aside>
                </div>
            </SettingsTabs.Root>
        </div>}
    </div>;
}

function AgentPrompt({prompt, ru, onSave}: {prompt: string; ru: boolean; onSave: (prompt: string) => void}) {
    const [draft, setDraft] = useState(prompt);
    return <form className="space-y-4 rounded-2xl border border-border bg-card p-5" onSubmit={event => {
        event.preventDefault();
        onSave(draft);
    }}>
        <label className="block space-y-2 text-sm font-medium">
            <span>{ru ? 'Инструкции агента' : 'Agent instructions'}</span>
            <textarea className={`${field} min-h-64 resize-y`} maxLength={64000} value={draft}
                      onChange={event => setDraft(event.target.value)}/>
        </label>
        <button className={button} disabled={draft === prompt}>{ru ? 'Сохранить' : 'Save'}</button>
    </form>;
}

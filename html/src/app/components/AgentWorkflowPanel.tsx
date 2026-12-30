import '../../styles/react-flow.css';
import { useEffect, useId, useMemo, useState } from 'react';
import { Background, Controls, Handle, Position, ReactFlow, useEdgesState, useNodesState, type Edge, type Node, type NodeProps } from '@xyflow/react';
import type { Language } from '../i18n';
import { apiRequest } from '../utils/api';
import {Blocks, Bot, Check, ChevronDown, Eye, Flag, GitBranch, Loader2, Plus, Play, Save, Trash2, X} from 'lucide-react';
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger} from './ui/dialog';
import {DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger} from './ui/dropdown-menu';
import {TooltipIconButton} from './ui/tooltip-icon-button';
import {AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle} from './ui/alert-dialog';
import {ExpandableCanvas} from './ExpandableCanvas';
import { AgentRunDetails } from './AgentRunDetails';
import { newChatId, type ChatAgent } from './AgentChatTree';

type Kind = 'start' | 'agent' | 'condition' | 'result' | 'plugin';
type StepNode = {
  id: string; kind: Kind; x: number; y: number;
  plugin?: string; agentId?: string; prompt?: string; path?: string; equals?: unknown;
};
type Transition = { source: string; target: string; branch?: string };
type Definition = { telegram?: string; name: string; exampleInput?: unknown; nodes: StepNode[]; edges: Transition[] };
type Saved = { id: string; version: number; definition: Definition };
type Run = { id: string; status: string; createdAt: string; input?: string; steps?: string; output?: string; error?: string };
type RunStep = { run_id?: string; nodeId: string; kind: Kind; branch?: string; output?: unknown; error?: string };

const button = 'rounded-lg border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'w-full rounded-lg border border-border bg-background px-3 py-2 text-sm';
const edgeID = ({ source, branch }: Transition) => `${source}:${branch ?? ''}`;

function WorkflowNode({ data, selected }: NodeProps) {
  return <div className={`min-w-40 rounded-xl border bg-card px-4 py-3 text-center text-sm ${data.disconnected ? 'border-destructive ring-2 ring-destructive/30' : selected ? 'border-electric-blue' : 'border-border'}`}>
    {data.kind !== 'start' && <Handle type="target" position={Position.Left} />}
    <div className="font-medium">{String(data.label)}</div>
    {data.kind === 'agent' && <div className="mt-1 max-w-48 break-words text-xs text-muted-foreground">
      {String(data.agentName)}
    </div>}
    {data.kind === 'condition' ? <>
      <div className="mt-1 text-right text-xs text-muted-foreground">{String(data.yes)}</div>
      <div className="text-right text-xs text-muted-foreground">{String(data.no)}</div>
      <Handle type="source" id="yes" position={Position.Right} style={{ top: '52%' }} />
      <Handle type="source" id="no" position={Position.Right} style={{ top: '77%' }} />
    </> : data.kind !== 'result' && <Handle type="source" position={Position.Right} />}
  </div>;
}

const nodeTypes = { workflow: WorkflowNode };

function starter(ru: boolean): Definition {
  return {
    name: ru ? 'Новый сценарий' : 'New workflow',
    nodes: [
      { id: 'start', kind: 'start', x: 0, y: 80 },
      { id: 'agent', kind: 'agent', x: 215, y: 80, prompt: ru ? 'Ответь на сообщение пользователя из поля message, учитывая историю messages. Верни текст ответа.' : 'Reply to the user message in message, using messages as conversation history. Return the reply text.' },
      { id: 'result', kind: 'result', x: 430, y: 80 },
    ],
    edges: [
      { source: 'start', target: 'agent' },
      { source: 'agent', target: 'result' },
    ],
  };
}

export function AgentWorkflowPanel({ projectID, owner, agents, language }: {
  projectID: number; owner: ChatAgent; agents: ChatAgent[]; language: Language;
}) {
  const ru = language === 'ru';
  const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(owner.id)}/workflows`;
  const labels = useMemo(() => ru
    ? { start: 'Входящее сообщение', agent: 'Вызвать агента', condition: 'Условие', result: 'Результат', plugin: 'Действие плагина' }
    : { start: 'Incoming message', agent: 'Call agent', condition: 'Condition', result: 'Result', plugin: 'Plugin action' }, [ru]);
  const yes = ru ? 'Да' : 'Yes';
  const no = ru ? 'Нет' : 'No';
  const [actions, setActions] = useState<Record<string, string>>({});
  const [items, setItems] = useState<Saved[]>([]);
  const [active, setActive] = useState<Saved>();
  const [definition, setDefinition] = useState(() => starter(ru));
  const [selectedID, setSelectedID] = useState('');
  const [comparison, setComparison] = useState<Record<string, string>>({});
  const [input, setInput] = useState('{}');
  const [runs, setRuns] = useState<Run[]>([]);
  const [run, setRun] = useState<Run>();
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteError, setDeleteError] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState('');
  const [createError, setCreateError] = useState('');
  const createNameID = useId();
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const disconnected = useMemo(() => {
    const start = definition.nodes.find(node => node.kind === 'start');
    const reached = new Set<string>();
    const pending = start ? [start.id] : [];
    while (pending.length) {
      const id = pending.pop()!;
      if (reached.has(id)) continue;
      reached.add(id);
      for (const edge of definition.edges) if (edge.source === id) pending.push(edge.target);
    }
    return definition.nodes.filter(node => !reached.has(node.id));
  }, [definition.nodes, definition.edges]);
  const disconnectedMessage = disconnected.length
    ? `${ru ? 'Нет пути от входящего сообщения к блокам' : 'No path from the incoming message to nodes'}: ${disconnected.map(node => `${labels[node.kind]} (#${definition.nodes.indexOf(node) + 1})`).join(', ')}. ${ru ? 'Соедините их стрелками с основной схемой или удалите лишние блоки.' : 'Connect them to the main graph or remove unused nodes.'}`
    : '';
  const selected = definition.nodes.find(node => node.id === selectedID);
  const dirty = !active || Object.keys(comparison).length > 0 || JSON.stringify(definition) !== JSON.stringify(active.definition);

  const targets = useMemo(() => agents.filter(agent => {
    let parent = agent.parentId;
    while (parent) {
      if (parent === owner.id) return true;
      parent = agents.find(item => item.id === parent)?.parentId;
    }
    return false;
  }), [agents, owner.id]);

  function loadDraft(item?: Saved) {
    setActive(item);
    setDefinition(item?.definition ?? starter(ru));
    setInput(item?.definition.exampleInput === undefined ? '{}' : JSON.stringify(item.definition.exampleInput, null, 2));
    setComparison({});
    setSelectedID('');
    setRun(undefined);
    setRuns([]);
    setError('');
  }

  useEffect(() => {
    const controller = new AbortController();
    void apiRequest<Record<string, string>>(`${base}/actions`, String, { signal: controller.signal }).then(setActions)
      .catch(cause => { if (!controller.signal.aborted) setError(cause.message); });
    void apiRequest<Saved[]>(base, String, { signal: controller.signal }).then(list => {
      setItems(list);
      loadDraft(list[0]);
    }).catch(cause => { if (!controller.signal.aborted) setError(cause.message); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [base]);

  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    void apiRequest<Run[]>(`${base}/${active.id}/runs`, String, { signal: controller.signal }).then(setRuns)
      .catch(cause => { if (!controller.signal.aborted) setError(cause.message); });
    return () => controller.abort();
  }, [base, active?.id]);

  useEffect(() => {
    setNodes(definition.nodes.map(node => ({
      id: node.id, type: 'workflow', position: { x: node.x, y: node.y },
      data: {
        disconnected: disconnected.some(item => item.id === node.id),
        kind: node.kind, label: node.kind === 'start' && definition.telegram ? (ru ? 'Telegram · Входящее сообщение' : 'Telegram · Incoming message') : (node.plugin && (actions[node.plugin] ?? node.plugin)) || labels[node.kind], yes, no,
        agentName: node.agentId && node.agentId !== owner.id
          ? targets.find(agent => agent.id === node.agentId)?.name ?? (ru ? 'Агент недоступен' : 'Agent unavailable')
          : owner.name,
      },
      selected: node.id === selectedID, deletable: node.kind !== 'start',
    })));
  }, [definition.nodes, definition.telegram, actions, selectedID, labels, yes, no, setNodes, targets, owner.id, owner.name, ru, disconnected]);

  useEffect(() => {
    setEdges(definition.edges.map(edge => ({
      ...edge, id: edgeID(edge), sourceHandle: edge.branch ?? null,
      label: edge.branch === 'yes' ? yes : edge.branch === 'no' ? no : undefined,
    })));
  }, [definition.edges, yes, no, setEdges]);

  async function action(task: () => Promise<void>) {
    setBusy(true);
    setError('');
    try {
      await task();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
    }
  }

  async function save() {
    if (disconnected.length) throw new Error(disconnectedMessage);
    const draft = {
      ...definition,
      nodes: definition.nodes.map(node => node.kind === 'condition' && comparison[node.id] !== undefined
        ? { ...node, equals: JSON.parse(comparison[node.id]) } : node),
    };
    const saved = await apiRequest<Saved>(active ? `${base}/${active.id}` : base, String, {
      method: active ? 'PUT' : 'POST',
      body: JSON.stringify({ definition: draft, version: active?.version ?? 0 }),
    });
    setItems(current => [saved, ...current.filter(item => item.id !== saved.id)]);
    setActive(saved);
    setDefinition(saved.definition);
    setComparison({});
  }

  async function execute() {
    if (!active || dirty) return;
    const completed = await apiRequest<Run>(`${base}/${active.id}/runs`, String, {
      method: 'POST', body: JSON.stringify({ input: JSON.parse(input) }),
    });
    setRun(completed);
    setRuns(current => [completed, ...current.filter(item => item.id !== completed.id)].slice(0, 20));
  }

  function patchNode(id: string, patch: Partial<StepNode>) {
    setDefinition(current => ({ ...current, nodes: current.nodes.map(node => node.id === id ? { ...node, ...patch } : node) }));
  }

  function removeNodes(ids: Set<string>) {
    setDefinition(current => ({
      ...current,
      nodes: current.nodes.filter(node => !ids.has(node.id)),
      edges: current.edges.filter(edge => !ids.has(edge.source) && !ids.has(edge.target)),
    }));
    if (ids.has(selectedID)) setSelectedID('');
    setComparison(current => Object.fromEntries(Object.entries(current).filter(([id]) => !ids.has(id))));
  }

  function choose(item?: Saved) {
    if (active && dirty && !window.confirm(ru ? 'Сменить сценарий без сохранения правок?' : 'Switch workflows without saving changes?')) return;
    loadDraft(item);
  }

  async function createWorkflow() {
    if (busy || !createName.trim()) return;
    if (new TextEncoder().encode(createName.trim()).length > 240) {setCreateError(ru ? 'Название слишком длинное.' : 'The name is too long.'); return;}
    setBusy(true); setCreateError('');
    try {
      const saved = await apiRequest<Saved>(base, String, {method: 'POST', body: JSON.stringify({definition: {...starter(ru), name: createName.trim()}, version: 0})});
      setItems(current => [saved, ...current]); loadDraft(saved); setCreateOpen(false); setCreateName('');
    } catch (cause) {setCreateError(cause instanceof Error ? cause.message : String(cause));}
    finally {setBusy(false);}
  }

  async function deleteWorkflow() {
    if (!active || busy) return;
    setBusy(true); setDeleteError('');
    try {
      await apiRequest(`${base}/${encodeURIComponent(active.id)}`, String, {method: 'DELETE'});
      const remaining = items.filter(item => item.id !== active.id);
      setItems(remaining); loadDraft(remaining[0]); setDeleteOpen(false); setError('');
    } catch (cause) {setDeleteError(cause instanceof Error ? cause.message : String(cause));}
    finally {setBusy(false);}
  }

  const steps: RunStep[] = run?.steps ? JSON.parse(run.steps) : [];

  return <Dialog open={createOpen} onOpenChange={open => {if (!busy) {setCreateOpen(open); setCreateError(''); if (!open) setCreateName('');}}}>
  <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{ru ? 'Новый сценарий' : 'New workflow'}</DialogTitle>
        <DialogDescription>{ru ? 'Укажите название. Будет создана схема с входом, вызовом агента и результатом.' : 'Enter a name. The initial graph contains an input, agent call and result.'}</DialogDescription>
      </DialogHeader>
      <form className="space-y-4" aria-busy={busy} onSubmit={event => {event.preventDefault(); void createWorkflow();}}>
        <div className="grid gap-2 text-sm">
          <label htmlFor={createNameID}>{ru ? 'Название сценария' : 'Workflow name'}</label>
          <input id={createNameID} className={field} required maxLength={120} disabled={busy} value={createName} onChange={event => setCreateName(event.target.value)}/>
        </div>
        {active && dirty && <p className="text-sm text-warning">{ru ? 'Несохранённые изменения текущего сценария будут отменены при переходе к новому.' : 'Unsaved edits to the current workflow will be discarded when opening the new one.'}</p>}
        {createError && <p role="alert" className="text-sm text-destructive">{createError}</p>}
        <DialogFooter>
          <TooltipIconButton label={ru ? 'Отмена' : 'Cancel'} disabled={busy} onClick={() => {setCreateOpen(false); setCreateName(''); setCreateError('');}}><X aria-hidden="true"/></TooltipIconButton>
          <TooltipIconButton type="submit" label={busy ? (ru ? 'Создание…' : 'Creating…') : (ru ? 'Создать сценарий' : 'Create workflow')} disabled={busy || !createName.trim()} className="bg-brand-solid text-white hover:bg-brand-solid/90 hover:text-white">
            {busy ? <Loader2 className="animate-spin" aria-hidden="true"/> : <Check aria-hidden="true"/>}
          </TooltipIconButton>
        </DialogFooter>
      </form>
    </DialogContent>
    <AlertDialog open={deleteOpen} onOpenChange={open => {if (!busy) {setDeleteOpen(open); setDeleteError('');}}}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{ru ? `Удалить сценарий «${active?.definition.name ?? ''}»?` : `Delete workflow “${active?.definition.name ?? ''}”?`}</AlertDialogTitle>
          <AlertDialogDescription>{ru ? 'Сценарий и журнал его запусков будут удалены без возможности восстановления.' : 'The workflow and its run history will be permanently deleted.'}</AlertDialogDescription>
        </AlertDialogHeader>
        {active && owner.settings?.workflowId === active.id && <p className="text-sm text-warning">{ru ? 'Этот сценарий выбран в режиме работы агента. После удаления выберите другой сценарий или обычный режим.' : 'This workflow is selected in the agent execution mode. After deletion, select another workflow or normal mode.'}</p>}
        {deleteError && <p role="alert" className="text-sm text-destructive">{deleteError}</p>}
        <AlertDialogFooter>
          <AlertDialogCancel asChild><TooltipIconButton disabled={busy} label={ru ? 'Отмена' : 'Cancel'}><X aria-hidden="true"/></TooltipIconButton></AlertDialogCancel>
          <TooltipIconButton className="bg-destructive text-white hover:bg-destructive/90 hover:text-white" disabled={busy || !active} onClick={() => void deleteWorkflow()}
            label={busy ? (ru ? 'Удаление…' : 'Deleting…') : (ru ? 'Удалить сценарий' : 'Delete workflow')}>
            {busy ? <Loader2 className="animate-spin" aria-hidden="true"/> : <Trash2 aria-hidden="true"/>}
          </TooltipIconButton>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
    <div className="flex flex-wrap items-center gap-2">
      <h3 className="mr-auto font-semibold">{ru ? 'Сценарии' : 'Workflows'} · {owner.name}</h3>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button type="button" className={`${button} inline-flex min-w-0 max-w-72 items-center gap-2`} disabled={busy || loading || !items.length} aria-label={ru ? 'Выбор сценария' : 'Select workflow'}>
            <span className="truncate">{active?.definition.name ?? (ru ? 'Нет сценариев' : 'No workflows')}</span><ChevronDown className="size-4 shrink-0" aria-hidden="true"/>
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-72 max-w-[calc(100vw-2rem)]">
          <DropdownMenuRadioGroup value={active?.id ?? ''} onValueChange={id => choose(items.find(item => item.id === id))}>
            {items.map(item => <DropdownMenuRadioItem key={item.id} value={item.id}><span className="truncate" title={item.definition.name}>{item.definition.name}</span></DropdownMenuRadioItem>)}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
      <DialogTrigger asChild><TooltipIconButton label={ru ? 'Добавить сценарий' : 'Add workflow'} disabled={busy || loading}><Plus aria-hidden="true"/></TooltipIconButton></DialogTrigger>

    </div>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {loading ? <p role="status">{ru ? 'Загрузка…' : 'Loading…'}</p> : !active ? <div className="grid justify-items-center gap-3 rounded-xl border border-dashed border-border p-10 text-center">
      <p className="text-sm text-muted-foreground">{ru ? 'Добавьте сценарий, чтобы открыть редактор схемы.' : 'Add a workflow to open the graph editor.'}</p>
      <DialogTrigger asChild><TooltipIconButton label={ru ? 'Добавить сценарий' : 'Add workflow'}><Plus aria-hidden="true"/></TooltipIconButton></DialogTrigger>
    </div> : <>
      <ExpandableCanvas ru={ru} className="space-y-4">{(toggle, expanded) => <>
      <div className={`flex shrink-0 flex-wrap items-center gap-2 ${expanded ? 'border-b border-border p-4' : ''}`}>
        <input className={`${field} max-w-80`} aria-label={ru ? 'Название сценария' : 'Workflow name'} value={definition.name}
               disabled={busy} onChange={event => setDefinition(current => ({ ...current, name: event.target.value }))} />
        <TooltipIconButton label={ru ? 'Сохранить сценарий' : 'Save workflow'} disabled={busy || !dirty} onClick={() => void action(save)}><Save aria-hidden="true"/></TooltipIconButton>
        <TooltipIconButton className="text-destructive hover:text-destructive" disabled={busy || !active}
          label={!active ? (ru ? 'Сначала сохраните сценарий' : 'Save the workflow first') : (ru ? 'Удалить сценарий' : 'Delete workflow')}
          onClick={() => {setDeleteError(''); setDeleteOpen(true);}}>
          <Trash2 aria-hidden="true" />
        </TooltipIconButton>
        <div role="group" aria-label={ru ? 'Добавить блок' : 'Add node'} className="flex items-center gap-2 border-l border-border pl-2">
          {(['agent', 'condition', 'result', 'plugin'] as const).map(kind => {
            const Icon = {agent: Bot, condition: GitBranch, result: Flag, plugin: Blocks}[kind];
            return <TooltipIconButton key={kind} label={`${ru ? 'Добавить блок' : 'Add node'}: ${labels[kind]}`} disabled={busy || definition.nodes.length >= 40 || (kind === 'plugin' && Object.keys(actions).length === 0)} onClick={() => {
              const id = newChatId();
              const node: StepNode = {id, kind, x: 130, y: 100};
              if (kind === 'condition') node.equals = true;
              if (kind === 'plugin') node.plugin = Object.keys(actions)[0];
              setDefinition(current => ({...current, nodes: [...current.nodes, node]}));
              setSelectedID(id);
            }}><Icon aria-hidden="true"/></TooltipIconButton>;
          })}
        </div>
        <div className="ml-auto">{toggle}</div>
      </div>
      {disconnectedMessage && <p role="status" className={`text-sm text-destructive ${expanded ? 'px-4' : ''}`}>{disconnectedMessage}</p>}
      <div className={`grid gap-4 lg:grid-cols-[minmax(0,1fr)_17rem] ${expanded ? 'min-h-0 flex-1 overflow-y-auto p-4' : ''}`}>
        <div className={`${expanded ? 'h-full min-h-64' : 'h-[440px]'} overflow-hidden rounded-xl border border-border bg-background`}>
          <ReactFlow className="cavitate-flow" nodes={nodes} edges={edges} nodeTypes={nodeTypes} fitView
                     onNodesChange={onNodesChange} onEdgesChange={onEdgesChange}
                     nodesDraggable={!busy} nodesConnectable={!busy} deleteKeyCode={busy ? null : ['Backspace', 'Delete']}
                     onNodeClick={(_, node) => setSelectedID(node.id)}
                     onNodeDragStop={(_, node) => patchNode(node.id, node.position)}
                     onNodesDelete={removed => removeNodes(new Set(removed.map(node => node.id)))}
                     onEdgesDelete={removed => setDefinition(current => ({
                       ...current, edges: current.edges.filter(edge => !removed.some(item => item.id === edgeID(edge))),
                     }))}
                     onConnect={connection => {
                       if (!connection.source || !connection.target || connection.source === connection.target) return;
                       const branch = connection.sourceHandle ?? undefined;
                       const edge = { source: connection.source, target: connection.target, branch };
                       setDefinition(current => ({ ...current, edges: [...current.edges.filter(item => edgeID(item) !== edgeID(edge)), edge] }));
                     }}>
            <Background />
            <Controls />
          </ReactFlow>
        </div>
        <fieldset className={`min-w-0 space-y-3 rounded-xl border border-border p-3 text-sm ${expanded ? 'lg:overflow-y-auto' : ''}`} disabled={busy}>
          <legend>{selected ? labels[selected.kind] : ru ? 'Настройки блока' : 'Node settings'}</legend>
          {!selected && <p className="text-muted-foreground">{ru ? 'Выберите блок на схеме.' : 'Select a node on the graph.'}</p>}
          {selected?.kind === 'agent' && <>
            <label className="block">{ru ? 'Агент' : 'Agent'}
              <select className={field} value={selected.agentId ?? ''} onChange={event => patchNode(selected.id, { agentId: event.target.value })}>
                <option value="">{owner.name} ({ru ? 'владелец' : 'owner'})</option>
                {targets.map(agent => <option key={agent.id} value={agent.id}>{agent.name}</option>)}
              </select>
            </label>
            <label className="block">{ru ? 'Задача для агента' : 'Agent task'}
              <textarea className={`${field} min-h-28`} value={selected.prompt ?? ''}
                        onChange={event => patchNode(selected.id, { prompt: event.target.value })} />
            </label>
            <p className="text-xs text-muted-foreground">{ru ? 'Модель берётся из настроек API выбранного агента.' : 'The selected agent uses its API model.'}</p>
          </>}
          {(selected?.kind === 'condition' || selected?.kind === 'result' || selected?.kind === 'agent') && <label className="block">
            {ru ? 'Путь к полю' : 'Field path'}
            <input className={field} placeholder="data.priority" value={selected.path ?? ''}
                   onChange={event => patchNode(selected.id, { path: event.target.value })} />
          </label>}
          {selected?.kind === 'condition' && <label className="block">{ru ? 'Равно (JSON)' : 'Equals (JSON)'}
            <input className={field} placeholder={'"high"'} value={comparison[selected.id] ?? JSON.stringify(selected.equals === undefined ? true : selected.equals)}
                   onChange={event => setComparison(current => ({ ...current, [selected.id]: event.target.value }))} />
          </label>}
          {selected?.kind === 'start' && <div className="space-y-2 text-xs text-muted-foreground">
            <p>{ru ? 'Общий вход из чата, Telegram или HTTP. Во входном JSON доступны message (или text), история messages и source: chat, telegram или http.' : 'Shared input from chat, Telegram or HTTP. Input JSON contains message (also text), messages history and source: chat, telegram or http.'}</p>
            <p>{ru ? 'Ответ возвращается в исходный канал автоматически. Подключение Telegram настраивается у агента в разделе «Плагины».' : 'Replies return to the originating channel automatically. Configure Telegram in the agent Plugins settings.'}</p>
          </div>}
          {selected?.kind === 'plugin' && <label className="block">
            {labels.plugin}
            <select className={field} value={selected.plugin ?? ''} onChange={event => patchNode(selected.id, { plugin: event.target.value })}>
              <option value="">{ru ? 'Выберите действие' : 'Select an action'}</option>
              {[...new Set([...Object.keys(actions), ...(selected.plugin ? [selected.plugin] : [])])].map(id =>
                <option key={id} value={id}>{id === 'telegram.send' ? (ru ? 'Telegram · Отправить сообщение' : 'Telegram · Send message') : actions[id] ?? id}</option>)}
            </select>
          </label>}
          {selected && selected.kind !== 'start' && <TooltipIconButton label={ru ? 'Удалить блок' : 'Delete node'} disabled={busy} className="text-destructive hover:text-destructive" onClick={() => removeNodes(new Set([selected.id]))}>
            <Trash2 aria-hidden="true"/>
          </TooltipIconButton>}
        </fieldset>
      </div>
      </>}</ExpandableCanvas>
      <section className="space-y-3 rounded-xl border border-border p-4">
        <label className="block text-sm">{ru ? 'Входные данные (JSON)' : 'Input (JSON)'}
          <textarea className={`${field} min-h-20 font-mono`} value={input} disabled={busy} onChange={event => setInput(event.target.value)} />
        </label>
        <TooltipIconButton label={dirty ? (ru ? 'Сохраните изменения перед запуском' : 'Save changes before running') : (ru ? 'Запустить сценарий' : 'Run workflow')} disabled={busy || dirty} onClick={() => void action(execute)}>
          {busy ? <Loader2 className="animate-spin" aria-hidden="true"/> : <Play aria-hidden="true"/>}
        </TooltipIconButton>
        <h4 className="font-semibold">{ru ? 'Журнал запусков' : 'Run history'}</h4>
        {runs.length === 0 && <p className="text-sm text-muted-foreground">{ru ? 'Запусков пока нет.' : 'No runs yet.'}</p>}
        <div className="space-y-2">{runs.map(item => <div key={item.id} className="flex items-center justify-between gap-3 rounded-xl border border-border p-3 text-sm">
          <div className="min-w-0"><p>{new Date(item.createdAt).toLocaleString()}</p><p className="text-xs text-muted-foreground">{({running: ru ? 'Выполняется' : 'Running', completed: ru ? 'Выполнено' : 'Completed', failed: ru ? 'Ошибка' : 'Failed'} as Record<string, string>)[item.status] ?? item.status}</p></div>
          <TooltipIconButton label={`${ru ? 'Открыть запуск' : 'Open run'}: ${new Date(item.createdAt).toLocaleString()}`} disabled={busy} aria-pressed={run?.id === item.id} onClick={() => {
            void action(async () => setRun(await apiRequest<Run>(`${base}/${active?.id}/runs/${item.id}`, String)));
          }}><Eye aria-hidden="true"/></TooltipIconButton>
        </div>)}</div>
        {run && <div className="space-y-2 text-sm">
          {run.error && <p role="alert" className="text-destructive">{run.error}</p>}
          {steps.map(step => <details key={step.nodeId} className="rounded-lg border border-border p-2">
            <summary>{labels[step.kind]}{step.branch ? ` · ${step.branch === 'yes' ? yes : no}` : ''}</summary>
            <pre className="max-h-48 overflow-auto whitespace-pre-wrap">{step.error ?? JSON.stringify(step.output, null, 2)}</pre>
            {step.run_id && <AgentRunDetails key={step.run_id} projectID={projectID} runID={step.run_id} ru={ru} />}
          </details>)}
          {run.output && <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded-lg bg-muted p-3">{run.output}</pre>}
        </div>}
      </section>
    </>}
  </div></Dialog>;
}

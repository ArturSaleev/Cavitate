import { useState, type FormEvent } from 'react';
import { Bot, ChevronDown, ChevronRight, Ellipsis, MessageSquare, Plus } from 'lucide-react';
import type { Language } from '../i18n';
import type { ProjectPromptProfile } from '../types';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from './ui/dropdown-menu';

export type AgentChat = {
  id: string;
  title: string;
  connection: string;
  model: string;
};

export type AgentImageSettings = {enabled: boolean; connection: string; model: string; hostModel: string};

export type AgentSettings = {
  images?: AgentImageSettings;
  executionMode?: 'normal' | 'workflow';
  workflowId?: string;
  memorySuggestions?: boolean;

  apiConnection?: string;
  apiModel?: string;
  recordRESTChats?: boolean;
  prompt: string;
  soul?: string;
  promptProfiles?: ProjectPromptProfile[];
  skillIds: string[];
  cliIds: number[];
  mcpIds: number[];
  fileFolderIds?: string[];
  ragIds: string[];
  cliWorkdirMode?: string;
  cliAllowedDirectories?: string[];
};

export function emptyAgentSettings(): AgentSettings {
  return { prompt: '', skillIds: [], cliIds: [], mcpIds: [], ragIds: [] };
}

export type ChatAgent = {
  apiAlias?: string;
  id: string;
  name: string;
  role: 'main' | 'subagent';
  settings: AgentSettings;
  position?: { x: number; y: number };
  parentId?: string;
  chats: AgentChat[];
};

export type ChatWorkspace = {
  agents: ChatAgent[];
  activeAgentId: string;
  activeChatId: string;
  links?: Array<{ source: string; target: string }>;
};

export function newChatId() {
  return Array.from(crypto.getRandomValues(new Uint32Array(4)), (part) => part.toString(36)).join('-');
}

export function readChatStorage<T>(key: string): T | undefined {
  try {
    const raw = localStorage.getItem(key);
    return raw ? JSON.parse(raw) as T : undefined;
  } catch {
    return undefined;
  }
}

export function writeChatStorage(key: string, value: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}

export function createAgentChat(previous?: AgentChat): AgentChat {
  return { id: newChatId(), title: '', connection: previous?.connection ?? '', model: previous?.model ?? '' };
}

export function loadChatWorkspace(storageKey: string, language: Language): ChatWorkspace {
  const saved = readChatStorage<ChatWorkspace>(storageKey);
  if (Array.isArray(saved?.agents) && saved.agents.length && saved.agents.every((agent) => Array.isArray(agent.chats) && agent.chats.length)) {
    return saved;
  }
  const chat = createAgentChat();
  const agent: ChatAgent = { id: newChatId(), name: language === 'ru' ? 'Основной агент' : 'Main agent', role: 'main', settings: emptyAgentSettings(), chats: [chat] };
  return { agents: [agent], activeAgentId: agent.id, activeChatId: chat.id };
}

export function AgentChatTree({ language, workspace, onSelect, onAddAgent, onAddChat, onRenameChat, onDeleteChat, onEditAgent, onDeleteAgent, onOpenAgent }: {
  language: Language;
  workspace: ChatWorkspace;
  onSelect: (agentId: string, chatId: string) => void;
  onAddAgent: (parentId: string) => void;
  onAddChat: (agentId: string) => void;
  onRenameChat: (agentId: string, chatId: string, title: string) => void;
  onDeleteChat: (agentId: string, chatId: string) => void;
  onEditAgent: (agentId: string) => void;
  onDeleteAgent: (agentId: string) => void;
  onOpenAgent?: (agentId: string) => void;
}) {
  const copy = language === 'ru'
    ? { heading: 'Агенты', subagent: 'Добавить субагента', editAgent: 'Редактировать агента', cancel: 'Отмена', newChat: 'Новый чат', rename: 'Переименовать', save: 'Сохранить', chatName: 'Название чата', remove: 'Удалить чат', actions: 'Действия', confirm: 'Удалить чат и всю его историю?', deleteAgent: 'Удалить субагента', confirmAgent: 'Удалить субагента вместе со всеми его чатами, историей и вложенными субагентами?' }
    : { heading: 'Agents', subagent: 'Add subagent', editAgent: 'Edit agent', cancel: 'Cancel', newChat: 'New chat', rename: 'Rename', save: 'Save', chatName: 'Chat name', remove: 'Delete chat', actions: 'Actions', confirm: 'Delete this chat and its entire history?', deleteAgent: 'Delete subagent', confirmAgent: 'Delete this subagent together with all its chats, history and nested subagents?' };
  const [collapsed, setCollapsed] = useState<string[]>([]);
  const [editor, setEditor] = useState<{ agentId: string; chatId: string }>();
  const [name, setName] = useState('');
  const childrenByParent = new Map<string | undefined, ChatAgent[]>();
  for (const agent of workspace.agents) {
    const siblings = childrenByParent.get(agent.parentId) ?? [];
    siblings.push(agent);
    childrenByParent.set(agent.parentId, siblings);
  }

  function edit(target: NonNullable<typeof editor>, initialName = '') {
    setName(initialName);
    setEditor(target);
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const value = name.trim();
    if (!value || !editor) return;
    onRenameChat(editor.agentId, editor.chatId, value);
    setEditor(undefined);
  }

  function nameForm(label: string, submit: string) {
    return <form onSubmit={save} className="my-1 flex flex-wrap gap-1.5 px-1">
      <input aria-label={label} placeholder={label} value={name} maxLength={100} autoFocus onChange={(event) => setName(event.target.value)} className="w-full min-w-0 rounded-lg border border-border bg-background px-2 py-1.5 text-sm" />
      <button className="rounded-lg bg-brand-solid px-2 py-1 text-sm text-white" disabled={!name.trim()}>{submit}</button>
      <button type="button" className="rounded-lg px-2 py-1 text-sm hover:bg-accent" onClick={() => setEditor(undefined)}>{copy.cancel}</button>
    </form>;
  }

  const actionButton = 'shrink-0 rounded-lg p-1.5 text-muted-foreground hover:bg-accent hover:text-foreground';

  function renderAgent(agent: ChatAgent) {
    const expanded = !collapsed.includes(agent.id);
    const Chevron = expanded ? ChevronDown : ChevronRight;
    return (
      <li key={agent.id}>
        <div className="flex items-center gap-0.5">
          <button type="button" aria-expanded={expanded} aria-label={`${expanded ? (language === 'ru' ? 'Свернуть' : 'Collapse') : (language === 'ru' ? 'Развернуть' : 'Expand')} · ${agent.name}`} onClick={() => setCollapsed((ids) => expanded ? [...ids, agent.id] : ids.filter((id) => id !== agent.id))} className={actionButton}><Chevron size={14} /></button>
          <button type="button" onClick={() => onOpenAgent?.(agent.id)} className="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-1 py-1.5 text-start text-sm font-medium hover:bg-accent">
            <Bot size={16} className="shrink-0 text-muted-foreground" />
            <span className="truncate" title={agent.name}>{agent.name}</span>
          </button>
          <button type="button" aria-label={`${copy.newChat} · ${agent.name}`} title={copy.newChat} className={actionButton} onClick={() => {
            setCollapsed((ids) => ids.filter((id) => id !== agent.id));
            onAddChat(agent.id);
          }}><Plus size={15} /></button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button type="button" className={actionButton} aria-label={`${copy.actions} · ${agent.name}`} title={copy.actions}><Ellipsis size={16} /></button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => {
                setCollapsed((ids) => ids.filter((id) => id !== agent.id));
                onAddAgent(agent.id);
              }}>{copy.subagent}</DropdownMenuItem>
              <DropdownMenuItem onSelect={() => onEditAgent(agent.id)}>{copy.editAgent}</DropdownMenuItem>
              {agent.parentId &&
                <DropdownMenuItem variant="destructive" onSelect={() => {
                  if (window.confirm(copy.confirmAgent)) {
                    setEditor(undefined);
                    onDeleteAgent(agent.id);
                  }
                }}>{copy.deleteAgent}</DropdownMenuItem>
              }
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
        {expanded && <ul className="ms-3 space-y-0.5 border-s border-border ps-1">
          {agent.chats.map((chat) => {
            const title = chat.title || copy.newChat;
            return <li key={chat.id}>
              {editor?.chatId === chat.id ? nameForm(copy.chatName, copy.save) : <div className="flex items-center gap-0.5">
                <button type="button" aria-current={chat.id === workspace.activeChatId ? 'true' : undefined} title={title} onClick={() => onSelect(agent.id, chat.id)} className="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-1.5 text-start text-sm text-muted-foreground hover:bg-accent hover:text-foreground aria-current:bg-accent aria-current:font-medium aria-current:text-foreground">
                  <MessageSquare size={14} className="shrink-0" />
                  <span className="truncate">{title}</span>
                </button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <button type="button" className={actionButton} aria-label={`${copy.actions} · ${title}`} title={copy.actions}><Ellipsis size={16} /></button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => edit({ agentId: agent.id, chatId: chat.id }, chat.title)}>{copy.rename}</DropdownMenuItem>
                    <DropdownMenuItem variant="destructive" onSelect={() => {
                      if (window.confirm(copy.confirm)) onDeleteChat(agent.id, chat.id);
                    }}>{copy.remove}</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>}
            </li>;
          })}
          {childrenByParent.get(agent.id)?.map(renderAgent)}
        </ul>}
      </li>
    );
  }

  return (
    <aside aria-label={copy.heading} className="w-full shrink-0 overflow-y-auto border-b border-border bg-sidebar/40 p-3 md:h-full md:border-r md:border-b-0">
      <div className="mb-2 flex items-center justify-between gap-2">
        <h2 className="px-2 text-sm font-semibold">{copy.heading}</h2>

      </div>
      <ul className="space-y-1">{childrenByParent.get(undefined)?.map(renderAgent)}</ul>
    </aside>
  );
}

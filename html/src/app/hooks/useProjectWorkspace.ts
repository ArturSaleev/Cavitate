import { useCallback, useEffect, useRef, useState } from 'react';
import type { ExportedMessageRepository } from '@assistant-ui/react';
import { APIRequestError, apiRequest } from '../utils/api';
import type { AgentChat, ChatWorkspace } from '../components/AgentChatTree';

export function agentProjectRequest<T>(projectID: number, path: string, init?: RequestInit) {
  return apiRequest<T>(`/api/pro/ai/projects/${projectID}${path}`, (status) => `HTTP ${status}`, init);
}

export function normalizeWorkspace(state: ChatWorkspace): ChatWorkspace {
  return {
    ...state, links: state.links ?? [],
    agents: state.agents.map(agent => ({
      ...agent, settings: {
        ...agent.settings,
        prompt: agent.settings?.prompt ?? '', skillIds: agent.settings?.skillIds ?? [],
        cliIds: agent.settings?.cliIds ?? [], mcpIds: agent.settings?.mcpIds ?? [], ragIds: agent.settings?.ragIds ?? [],
        fileFolderIds: agent.settings?.fileFolderIds ?? [],
      },
    })),
  };
}

function comparableWorkspace(state: ChatWorkspace) {
  return JSON.stringify(normalizeWorkspace(state), (_, value: unknown) =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? Object.fromEntries(Object.entries(value).sort(([a], [b]) => a.localeCompare(b)))
      : value);
}

function appendedChats(base: ChatWorkspace, remote: ChatWorkspace) {
  const additions = new Map<string, AgentChat[]>();
  const withoutAdditions = { ...remote, agents: remote.agents.map(agent => {
    const old = base.agents.find(item => item.id === agent.id);
    if (!old || agent.chats.length <= old.chats.length) return agent;
    const count = agent.chats.length - old.chats.length;
    const newChats = agent.chats.slice(0, count);
    if (newChats.some(chat => old.chats.some(item => item.id === chat.id))) return agent;
    additions.set(agent.id, newChats);
    return { ...agent, chats: agent.chats.slice(count) };
  }) };
  return comparableWorkspace(withoutAdditions) === comparableWorkspace(base) ? additions : undefined;
}

type WorkspaceSnapshot = { state: ChatWorkspace; version: number };

type HistoryEntry = {
  history: ExportedMessageRepository;
  version: number;
  pending?: ExportedMessageRepository;
  saving?: Promise<void>;
};

export function useProjectWorkspace(projectID: number | undefined, initial: ChatWorkspace, version = 1) {
  const [workspace, renderWorkspace] = useState(initial);
  const [error, setError] = useState('');
  const current = useRef(workspace);
  const setWorkspace = useCallback((update: (state: ChatWorkspace) => ChatWorkspace) => {
    current.current = update(current.current);
    renderWorkspace(current.current);
  }, []);
  const saved = useRef(JSON.stringify(initial));
  const server = useRef<WorkspaceSnapshot>({ state: initial, version });
  const running = useRef<Promise<void> | undefined>(undefined);
  const blocked = useRef(false);
  const histories = useRef(new Map<string, HistoryEntry>());
  const report = useCallback((cause: unknown) => {
    setError(cause instanceof Error ? cause.message : String(cause));
  }, []);

  const flushWorkspace = useCallback((): Promise<void> => {
    if (!projectID) return Promise.resolve();
    if (running.current) return running.current;
    if (blocked.current) return Promise.reject(new Error('Reload the project to resolve the save conflict.'));
    const save = async () => {
      let retries = 0;
      while (JSON.stringify(current.current) !== saved.current) {
        const state = current.current;
        const encoded = JSON.stringify(state);
        try {
          const response = await agentProjectRequest<WorkspaceSnapshot>(projectID, '/workspace', {
            method: 'PUT', body: JSON.stringify({ state, version: server.current.version }),
          });
          server.current = response;
          saved.current = encoded;
          retries = 0;
        } catch (cause) {
          if (!(cause instanceof APIRequestError) || cause.status !== 409 || retries >= 3) throw cause;
          const latest = await agentProjectRequest<WorkspaceSnapshot>(projectID, '/workspace', { cache: 'no-store' });
          const additions = appendedChats(server.current.state, latest.state);
          if (!additions) throw cause;
          retries++;
          server.current = latest;
          setWorkspace(local => ({ ...local, agents: local.agents.map(agent => {
            const chats = additions.get(agent.id);
            if (!chats?.length) return agent;
            return { ...agent, chats: [...chats.filter(chat => !agent.chats.some(item => item.id === chat.id)), ...agent.chats] };
          }) }));
        }
      }
    };
    const task = save().catch((cause) => {
      blocked.current = true;
      // Keep a recovery copy if the server is unavailable or rejects a stale revision.
      try { localStorage.setItem(`cavitate:project-recovery:${projectID}`, JSON.stringify(current.current)); } catch {}
      report(cause);
      throw cause;
    }).finally(() => { running.current = undefined; });
    running.current = task;
    return task;
  }, [projectID, report, setWorkspace]);

  useEffect(() => { void flushWorkspace().catch(() => {}); }, [workspace, flushWorkspace]);

  const loadHistory = useCallback(async (chatID: string) => {
    const cached = histories.current.get(chatID);
    if (cached) return cached.history;
    if (!projectID) return { messages: [] } as ExportedMessageRepository;
    await flushWorkspace();
    const entry = await agentProjectRequest<HistoryEntry>(projectID, `/chats/${encodeURIComponent(chatID)}`);
    histories.current.set(chatID, entry);
    return entry.history;
  }, [projectID, flushWorkspace]);

  const saveHistory = useCallback((chatID: string, history: ExportedMessageRepository) => {
    const belongs = () => current.current.agents.some((agent) => agent.chats.some((chat) => chat.id === chatID));
    if (!projectID || !belongs()) return;
    const entry = histories.current.get(chatID);
    if (!entry) return;
    entry.history = history;
    entry.pending = history;
    if (entry.saving) return;
    const save = async () => {
      await flushWorkspace();
      while (entry.pending && belongs()) {
        const snapshot = entry.pending;
        entry.pending = undefined;
        const response = await agentProjectRequest<{ version: number }>(projectID, `/chats/${encodeURIComponent(chatID)}`, {
          method: 'PUT', body: JSON.stringify({ history: snapshot, version: entry.version }),
        });
        entry.version = response.version;
      }
    };
    entry.saving = save().catch((cause) => {
      try { localStorage.setItem(`cavitate:history-recovery:${projectID}:${chatID}`, JSON.stringify(entry.history)); } catch {}
      report(cause);
    }).finally(() => { entry.saving = undefined; });
  }, [projectID, flushWorkspace, report]);

  return { workspace, setWorkspace, error, loadHistory, saveHistory, flushWorkspace };
}

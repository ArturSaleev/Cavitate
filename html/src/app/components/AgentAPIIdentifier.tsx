import { useId } from 'react';
import type { ChatAgent } from './AgentChatTree';

const format = /^[a-z0-9][a-z0-9_-]{0,59}$/;

export function agentAPIIdentifierError(value: string, agents: ChatAgent[], ru: boolean, exceptID?: string) {
  if (!value) return '';
  if (!format.test(value)) return ru ? 'Используй до 60 символов: a–z, 0–9, дефис или подчёркивание.' : 'Use up to 60 characters: a–z, 0–9, hyphens or underscores.';
  if (agents.some(agent => agent.id !== exceptID && (agent.id.toLowerCase() === value || agent.apiAlias === value))) {
    return ru ? 'Этот идентификатор уже занят в проекте.' : 'This identifier is already used in this project.';
  }
  return '';
}

export function suggestAgentAPIIdentifier(name: string, agents: ChatAgent[]) {
  const base = name.trim().toLowerCase().replace(/\s+/g, '-');
  if (!format.test(base)) return '';
  let result = base;
  for (let n = 2; agentAPIIdentifierError(result, agents, false); n++) {
    const suffix = `-${n}`;
    result = base.slice(0, 60 - suffix.length) + suffix;
  }
  return result;
}

export function AgentAPIIdentifier({value, onChange, ru, error, placeholder}: {
  value: string; onChange: (value: string) => void; ru: boolean; error: string; placeholder?: string;
}) {
  const id = useId();
  return <div className="grid min-w-0 gap-1 text-sm">
    <label htmlFor={id}>{ru ? 'API-идентификатор' : 'API identifier'}</label>
    <input id={id} className="w-full min-w-0 rounded-lg border border-border bg-background px-2 py-1.5 font-mono text-sm"
      autoComplete="off" spellCheck={false} maxLength={60} value={value} onChange={event => onChange(event.target.value)}
      aria-invalid={!!error} aria-describedby={error ? id + "-error" : undefined} placeholder={placeholder ?? 'story-editor'} />
    {error && <span id={id + "-error"} role="alert" className="text-xs text-destructive">{error}</span>}
  </div>;
}

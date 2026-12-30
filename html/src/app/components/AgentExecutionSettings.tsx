import {useEffect, useState} from 'react';
import {apiRequest} from '../utils/api';
import type {AgentSettings} from './AgentChatTree';

type Workflow = {id: string; definition: {name: string}};
const field = 'w-full rounded-xl border border-border bg-background px-3 py-2 text-sm';

export function AgentExecutionSettings({projectID, agentID, settings, ru, onChange}: {
    projectID: number; agentID: string; settings: AgentSettings; ru: boolean;
    onChange: (changes: Partial<AgentSettings>) => void;
}) {
    const [workflows, setWorkflows] = useState<Workflow[]>([]);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(true);
    useEffect(() => {
        let active = true;
        setLoading(true);
        setError('');
        apiRequest<Workflow[]>(`/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agentID)}/workflows`, String)
            .then(rows => {if (active) setWorkflows(rows);})
            .catch(cause => {if (active) setError(String(cause));})
            .finally(() => {if (active) setLoading(false);});
        return () => {active = false;};
    }, [projectID, agentID]);
    const selected = settings.workflowId ?? '';
    return <section className="space-y-3 rounded-2xl border border-border bg-card p-5">
        <label className="block space-y-2 text-sm font-medium">
            <span>{ru ? 'Режим работы' : 'Execution mode'}</span>
            <select className={field} value={settings.executionMode ?? 'normal'} onChange={event => {
                const executionMode = event.target.value as 'normal' | 'workflow';
                onChange({executionMode, ...(executionMode === 'workflow' ? {workflowId: workflows.some(item => item.id === selected) ? selected : workflows[0]?.id} : {})});
            }}>
                <option value="normal">{ru ? 'Обычный агент' : 'Normal agent'}</option>
                <option value="workflow" disabled={loading || !!error || workflows.length === 0}>{ru ? 'По сценарию' : 'Workflow'}</option>
            </select>
        </label>
        {settings.executionMode === 'workflow' && <label className="block space-y-2 text-sm font-medium">
            <span>{ru ? 'Сценарий' : 'Workflow'}</span>
            <select className={field} value={selected} disabled={loading || !!error} onChange={event => onChange({workflowId: event.target.value})}>
                {!workflows.some(item => item.id === selected) && <option value={selected} disabled>{ru ? 'Сценарий недоступен — выберите другой' : 'Workflow unavailable — select another'}</option>}
                {workflows.map(item => <option key={item.id} value={item.id}>{item.definition.name}</option>)}
            </select>
        </label>}
        <p className="text-sm text-muted-foreground">{settings.executionMode === 'workflow'
            ? (ru ? 'Запросы из чата, API и расписания проходят по выбранной схеме. Prompt, Soul, Skills и память используются внутри шагов агентов.' : 'Chat, API and scheduled requests follow the selected workflow. Prompt, Soul, Skills and memory apply within agent steps.')
            : (ru ? 'Агент отвечает по своим инструкциям и использует назначенные инструменты.' : 'The agent follows its instructions and uses its assigned tools.')}</p>
        {!loading && !error && workflows.length === 0 && <p className="text-sm text-muted-foreground">{ru ? 'Сначала создайте и сохраните сценарий в Project → Сценарии.' : 'First create and save a workflow in Project → Workflows.'}</p>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </section>;
}

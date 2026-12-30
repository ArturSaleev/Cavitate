import {useEffect, useState} from 'react';
import type {Language} from '../i18n';
import type {ChatAgent} from './AgentChatTree';
import {AgentRunDetails, agentRunSummaries} from './AgentRunDetails';
import {apiRequest} from '../utils/api';
import {History, RefreshCw, Settings2} from 'lucide-react';
import {TooltipIconButton} from './ui/tooltip-icon-button';
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger} from './ui/dialog';

type Delegation = {
    agentId: string;
    targetId: string;
    id: string;
    targetName: string;
    task: string;
    result: string;
    error: string;
    background?: boolean;
    run_id?: string;
    status: 'queued' | 'running' | 'completed' | 'failed' | 'canceled';
    createdAt: string;
};

type Usage = {requests: number; chats: number};

export function AgentUsagePanel({projectID, agent, language, children, onEditAgent, onRecordRESTChats}: {
    children: ChatAgent[];
    projectID: number;
    agent: ChatAgent;
    language: Language;
    onRecordRESTChats: (enabled: boolean) => void;
    onEditAgent: () => void;
}) {
    const ru = language === 'ru';
    const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agent.id)}`;
    const [usage, setUsage] = useState<Usage>();
    const [restOpen, setRESTOpen] = useState(false);
    const [delegationsOpen, setDelegationsOpen] = useState(false);
    const [error, setError] = useState('');
    const [delegations, setDelegations] = useState<Delegation[]>();
    const [delegationError, setDelegationError] = useState('');
    const [taskTarget, setTaskTarget] = useState('');
    const [taskText, setTaskText] = useState('');
    const [taskBusy, setTaskBusy] = useState(false);
    const [refresh, setRefresh] = useState(0);
    const [copied, setCopied] = useState(false);
    const apiID = agent.apiAlias || agent.id;
    useEffect(() => setCopied(false), [apiID]);
    const endpoint = `${window.location.origin}/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(apiID)}/completions`;
    const alias = `cavitate/${projectID}/${apiID}`;
    const example = [
        `curl -N '${endpoint}'`,
        '  -H "Authorization: Bearer ${CAVITATE_API_TOKEN}"',
        "  -H 'Content-Type: application/json'",
        `  --data '{"stream":true,"session_id":"my-dialog","messages":[{"role":"user","content":"Hello"}]}'`,
    ].join(' \\\n');
    const button = 'rounded-xl border border-border px-3 py-2 text-sm hover:bg-accent';

    useEffect(() => {
        const controller = new AbortController();
        setError('');
        void apiRequest<Usage>(`${base}/usage`, status => `HTTP ${status}`, {signal: controller.signal})
            .then(setUsage)
            .catch(cause => {
                if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : String(cause));
            });
        return () => controller.abort();
    }, [base, refresh]);

    useEffect(() => {
        if (!delegationsOpen) return;
        const controller = new AbortController();
        setDelegationError('');
        setDelegations(undefined);
        void apiRequest<Delegation[]>(`${base}/delegations`, status => `HTTP ${status}`, {signal: controller.signal})
            .then(result => { if (!controller.signal.aborted) setDelegations(result); })
            .catch(cause => {
                if (!controller.signal.aborted) setDelegationError(cause instanceof Error ? cause.message : String(cause));
            });
        return () => controller.abort();
    }, [base, refresh, delegationsOpen]);

    useEffect(() => {
        if (!delegationsOpen || !delegations?.some(item => item.background && (item.status === 'queued' || item.status === 'running'))) return;
        const timer = setTimeout(() => setRefresh(value => value + 1), 3000);
        return () => clearTimeout(timer);
    }, [delegationsOpen, delegations]);
    async function taskAction(task: () => Promise<void>) {
        setTaskBusy(true); setDelegationError('');
        try {await task(); setRefresh(value => value + 1);} catch (cause) {setDelegationError(String(cause));} finally {setTaskBusy(false);}
    }
    const statuses = ru
        ? {queued: 'В очереди', canceled: 'Отменено', running: 'В работе', completed: 'Выполнено', failed: 'Ошибка'}
        : {queued: 'Queued', canceled: 'Canceled', running: 'Running', completed: 'Completed', failed: 'Failed'};

    return <div className="space-y-4">
        <section className="space-y-3 rounded-2xl border border-border bg-card p-4">
            <div className="flex items-center justify-between gap-2">
                <label className="flex items-center gap-2 text-sm font-semibold">
                    <input type="checkbox" checked={agent.settings?.recordRESTChats !== false}
                        onChange={event => {onRecordRESTChats(event.target.checked); if (!event.target.checked) setRESTOpen(false);}} />
                    REST API
                </label>
                <Dialog open={restOpen && agent.settings?.recordRESTChats !== false} onOpenChange={setRESTOpen}>
                    {agent.settings?.recordRESTChats !== false && <DialogTrigger asChild>
                        <TooltipIconButton className="size-8 rounded-lg" label={ru ? 'Настройки REST API' : 'REST API settings'}>
                            <Settings2 aria-hidden="true" />
                        </TooltipIconButton>
                    </DialogTrigger>}
                    <DialogContent className="sm:max-w-2xl">
                        <DialogHeader>
                            <DialogTitle>REST API</DialogTitle>
                            <DialogDescription>{ru ? 'Адреса и пример вызова. Модель выбирается в отдельном разделе «Модель агента».' : 'Endpoints and an example request. Configure the model in Agent model settings.'}</DialogDescription>
                        </DialogHeader>
                        <div className="min-w-0 space-y-4">
                            <div className="flex flex-wrap items-center gap-3 text-sm">
                                <span>{ru ? 'API-идентификатор' : 'API identifier'} <code className="break-all">{apiID}</code></span>
                                <button className={button} onClick={() => {setRESTOpen(false); onEditAgent();}}>{ru ? 'Редактировать агента' : 'Edit agent'}</button>
                            </div>
                            <label className="block text-sm">POST
                                <input readOnly value={endpoint} className="mt-1 w-full rounded-lg border border-border bg-background p-2 font-mono text-xs" />
                            </label>
                            <label className="block text-sm">GET · {ru ? 'Показатели использования' : 'Usage'}
                                <input readOnly value={`${window.location.origin}${base}/usage`}
                                       className="mt-1 w-full rounded-lg border border-border bg-background p-2 font-mono text-xs" />
                            </label>
                            <p className="text-sm text-muted-foreground">{ru
                                ? 'Требуется токен Cavitate с правом pro:admin. stream: true возвращает SSE, stream: false — JSON. Один session_id продолжает один диалог. Без него запрос разовый.'
                                : 'A Cavitate token with pro:admin is required. Use stream: true for SSE or stream: false for JSON. Reuse session_id to continue a conversation. Omit it for a standalone request.'}</p>
                            <p className="text-sm text-muted-foreground">
                                <code>/v1/chat/completions</code> · <code>model: {alias}</code>
                            </p>
                            <pre className="overflow-x-auto rounded-lg bg-muted p-3 text-xs">{example}</pre>
                            <button className={button} onClick={() => {
                                void navigator.clipboard?.writeText(example).then(() => setCopied(true)).catch(() => setCopied(false));
                            }}>{copied ? ru ? 'Скопировано' : 'Copied' : ru ? 'Скопировать curl' : 'Copy curl'}</button>
                        </div>
                    </DialogContent>
                </Dialog>
            </div>
            <p className="text-xs text-muted-foreground">{ru ? 'Сохранять входные сообщения и ответ каждого REST-вызова в чате.' : 'Save input messages and the reply from each REST call in a chat.'}</p>
        </section>
        <section className="space-y-3 rounded-2xl border border-border bg-card p-4">
            <div className="flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold">{ru ? 'Использование агента' : 'Agent usage'}</h3>
                <TooltipIconButton className="size-8 rounded-lg" label={ru ? 'Обновить использование' : 'Refresh usage'} onClick={() => setRefresh(value => value + 1)}>
                    <RefreshCw aria-hidden="true" />
                </TooltipIconButton>
            </div>
            <dl className="grid grid-cols-2 gap-2">
                {[
                    [ru ? 'Запросы к модели' : 'Model requests', usage?.requests ?? '—'],
                    [ru ? 'Чаты' : 'Chats', usage?.chats ?? '—'],
                ].map(([label, value]) => <div key={label} className="rounded-xl border border-border p-3">
                    <dt className="text-xs text-muted-foreground">{label}</dt>
                    <dd className="mt-1 font-semibold tabular-nums">{value}</dd>
                </div>)}
            </dl>
            {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        </section>
        <Dialog open={delegationsOpen} onOpenChange={setDelegationsOpen}>
            <DialogTrigger asChild>
                <button type="button" className={`${button} flex w-full items-center gap-2 text-left`}>
                    <History className="size-4 shrink-0" aria-hidden="true" />{ru ? 'Журнал поручений' : 'Delegation history'}
                </button>
            </DialogTrigger>
            <DialogContent className="sm:max-w-2xl">
                <DialogHeader>
                    <DialogTitle>{ru ? 'Журнал поручений' : 'Delegation history'}</DialogTitle>
                    <DialogDescription>{ru ? 'Последние 20 поручений прямым субагентам с сохранённой моделью API.' : 'The latest 20 tasks delegated to direct subagents with a saved API model.'}</DialogDescription>
                </DialogHeader>
                <div className="min-w-0 space-y-3">
                    <form className="space-y-3 rounded-xl border border-border p-3" onSubmit={event => {event.preventDefault(); void taskAction(async () => {
                        await apiRequest(`${base}/delegations/tasks`, String, {method: 'POST', body: JSON.stringify({agent_id: taskTarget, task: taskText})}); setTaskText('');
                    });}}>
                        <h4 className="font-medium">{ru ? 'Фоновое поручение' : 'Background task'}</h4>
                        <p className="text-xs text-muted-foreground">{ru ? 'Задача выполняется в фоне до 30 минут. Результат сохранится здесь. Отмена не откатывает уже выполненные изменения файлов.' : 'Runs in the background for up to 30 minutes. The result is saved here. Canceling does not undo completed file changes.'}</p>
                        <select aria-label={ru ? 'Исполнитель поручения' : 'Task assignee'} className="w-full rounded-xl border border-border bg-background p-2" value={taskTarget} onChange={event => setTaskTarget(event.target.value)}>
                            <option value="">{ru ? 'Выберите субагента' : 'Select subagent'}</option>
                            {children.map(child => <option key={child.id} value={child.id} disabled={!child.settings?.apiConnection || !child.settings?.apiModel}>{child.name}{(!child.settings?.apiConnection || !child.settings?.apiModel) ? (ru ? ' — настройте модель' : ' — configure model') : ''}</option>)}
                        </select>
                        <textarea aria-label={ru ? 'Текст поручения' : 'Task instructions'} className="min-h-24 w-full rounded-xl border border-border bg-background p-2" maxLength={16000} value={taskText} onChange={event => setTaskText(event.target.value)}/>
                        <button className={button} disabled={taskBusy || !taskTarget || !taskText.trim()}>{ru ? 'Запустить в фоне' : 'Start background task'}</button>
                    </form>
                    <button className={button} onClick={() => setRefresh(value => value + 1)}>{ru ? 'Обновить' : 'Refresh'}</button>
                    {!delegationError && !delegations && <p role="status" className="text-sm text-muted-foreground">{ru ? 'Загрузка поручений…' : 'Loading delegated tasks…'}</p>}
                    {delegationError && <p role="alert" className="text-sm text-destructive">{delegationError}</p>}
                    {!delegationError && delegations?.length === 0 &&
                        <p className="text-sm text-muted-foreground">{ru ? 'Поручений пока нет.' : 'No delegated tasks yet.'}</p>}
                    {delegations?.map(entry => <details key={entry.id} className="rounded-xl border border-border p-3 text-sm">
                        <summary className="cursor-pointer">
                            {entry.targetId === agent.id ? (ru ? 'Входящее поручение' : 'Incoming task') : entry.targetName} · {statuses[entry.status]} · {new Date(entry.createdAt).toLocaleString(ru ? 'ru-RU' : 'en-US')}
                        </summary>
                        <dl className="mt-3 space-y-2">
                            <div>
                                <dt className="font-medium">{ru ? 'Задача' : 'Task'}</dt>
                                <dd className="whitespace-pre-wrap break-words">{entry.task}</dd>
                            </div>
                            {(entry.result || entry.error) && <div>
                                <dt className="font-medium">{entry.error ? statuses.failed : ru ? 'Результат' : 'Result'}</dt>
                                <dd className="whitespace-pre-wrap break-words">{entry.error ? (agentRunSummaries(ru)[entry.error] ?? entry.error) : entry.result}</dd>
                            </div>}
                        </dl>
                        {entry.background && entry.agentId === agent.id && (entry.status === 'queued' || entry.status === 'running') && <button className={`${button} mt-3`} disabled={taskBusy} onClick={() => void taskAction(async () => {await apiRequest(`${base}/delegations/tasks/${encodeURIComponent(entry.id)}/cancel`, String, {method:'POST'});})}>{ru ? 'Отменить поручение' : 'Cancel task'}</button>}
                        {entry.run_id && <AgentRunDetails projectID={projectID} runID={entry.run_id} ru={ru}/>}
                    </details>)}
                </div>
            </DialogContent>
        </Dialog>
    </div>;
}

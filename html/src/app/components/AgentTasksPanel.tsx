import {useEffect, useState} from 'react';
import {apiRequest} from '../utils/api';
import {AgentRunDetails, agentRunSummaries} from './AgentRunDetails';

type Task = {id: string; agentId: string; targetId: string; targetName: string; background: boolean; status: string; task: string; result?: string; error?: string; run_id?: string};

/** A saved task is visible both to its caller and to its executor, without
 * creating an unrelated conversation or resending the model request. */
export function AgentTasksPanel({projectID, agentID, chatID, ru}: {projectID: number; agentID: string; chatID?: string; ru: boolean}) {
    const [tasks, setTasks] = useState<Task[]>([]);
    const [error, setError] = useState('');
    const [refresh, setRefresh] = useState(0);
    const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agentID)}`;
    useEffect(() => {
        const controller = new AbortController();
        let timer: ReturnType<typeof setTimeout>;
        setTasks([]); setError('');
        async function load() {
            try {
                const data = await apiRequest<Task[]>(`${base}/delegations${chatID ? `?chatID=${encodeURIComponent(chatID)}` : ''}`, String, {signal:controller.signal});
                if (controller.signal.aborted) return;
                setTasks(data.filter(item => item.background || item.targetId === agentID)); setError('');
            } catch (cause) {if (!controller.signal.aborted) setError(String(cause));}
            if (!controller.signal.aborted) timer = setTimeout(load, 3000);
        }
        void load();
        return () => {controller.abort(); clearTimeout(timer);};
    }, [base, agentID, chatID, refresh]);
    if (!tasks.length && !error) return null;
    const status: Record<string,string> = ru ? {queued:'В очереди', running:'Выполняется', completed:'Готово', canceled:'Отменено', failed:'Ошибка'} : {queued:'Queued',running:'Running',completed:'Completed',canceled:'Canceled',failed:'Failed'};
    return <section aria-label={ru ? 'Поручения агента' : 'Agent tasks'} className="max-h-[45vh] shrink-0 space-y-2 overflow-y-auto rounded-xl border border-border bg-card p-3 text-sm">
        <h3 className="font-semibold">{ru ? 'Поручения и результаты' : 'Tasks and results'}</h3>
        {error && <p role="alert" className="text-destructive">{error}</p>}
        {tasks.map((task,index) => <details key={task.id} open={index === 0} className="rounded-lg border border-border p-3">
            <summary className="cursor-pointer font-medium">{task.targetId === agentID ? (ru ? 'Входящее поручение' : 'Incoming task') : task.targetName} · {status[task.status] ?? task.status}</summary>
            <div className="mt-2 space-y-2">
                <p className="whitespace-pre-wrap break-words">{task.task}</p>
                {task.status === 'queued' && <p role="status" className="text-muted-foreground">{ru ? 'Ожидает свободного исполнителя и завершения текущего запроса проекта.' : 'Waiting for the worker and current project request to finish.'}</p>}
                {task.result && <div><h4 className="font-medium">{ru ? 'Результат' : 'Result'}</h4><p className="whitespace-pre-wrap break-words">{task.result}</p></div>}
                {task.error && <p className="text-destructive">{agentRunSummaries(ru)[task.error] ?? task.error}</p>}
                {task.run_id && <AgentRunDetails projectID={projectID} runID={task.run_id} ru={ru}/>}
                {task.background && task.agentId === agentID && (task.status === 'running' || task.status === 'queued') && <button className="rounded-lg border border-border px-3 py-2" onClick={() => {
                    void apiRequest(`${base}/delegations/tasks/${encodeURIComponent(task.id)}/cancel`,String,{method:'POST'})
                        .then(() => setRefresh(value => value + 1)).catch(cause => setError(String(cause)));
                }}>{ru ? 'Отменить' : 'Cancel'}</button>}
                <code className="break-all text-xs text-muted-foreground">{task.id}</code>
            </div>
        </details>)}
    </section>;
}

import {AgentTasksPanel} from './AgentTasksPanel';
import {useEffect, useState} from 'react';
import {apiRequest} from '../utils/api';
import {AgentRunDetails, agentRunSummaries} from './AgentRunDetails';

export type RestRun = {run_id: string; source?: string; summary?: string; createdAt: string; durationMs: number; status: 'running' | 'partial' | 'completed' | 'failed' | 'canceled'};

type TranscriptMessage = {
    id: string;
    content: {type: string; text?: string; image?: string}[];
    metadata?: {custom?: {restRole?: string; restModel?: string; restError?: string; restFinishReason?: string}};
};
type Transcript = {messages: {message: TranscriptMessage}[]};

export function RunTranscript({base, run, ru, refresh}: {base: string; run: RestRun; ru: boolean; refresh: number}) {
    const [transcript, setTranscript] = useState<Transcript | null>();
    const [error, setError] = useState('');
    useEffect(() => {
        const controller = new AbortController();
        setError('');
        void apiRequest<Transcript | null>(`${base}/runs/${encodeURIComponent(run.run_id)}/transcript`,
            status => `HTTP ${status}`, {signal: controller.signal})
            .then(result => { if (!controller.signal.aborted) setTranscript(result); })
            .catch(cause => { if (!controller.signal.aborted) setError(String(cause)); });
        return () => controller.abort();
    }, [base, run.run_id, run.status, refresh]);

    if (error) return <p role="alert" className="text-destructive">{error}</p>;
    if (transcript === undefined) return <p>{ru ? 'Загрузка…' : 'Loading…'}</p>;
    if (transcript === null) return <p className="text-muted-foreground">{run.status === 'running'
        ? (ru ? 'Вход и ответ появятся после завершения вызова.' : 'Input and reply will appear when the call ends.')
        : (ru ? 'Вход и ответ для этого вызова не сохранились.' : 'Input and reply were not saved for this call.')}</p>;

    return <div className="space-y-3">
        {transcript.messages.filter(({message}) => !!message.metadata?.custom?.restRole).map(({message}) => {
            const meta = message.metadata?.custom;
            const isReply = meta?.restRole === 'response';
            return <section key={message.id} className="space-y-2 rounded-lg border border-border p-3">
                <h4 className="font-medium">{isReply ? (ru ? 'Ответ' : 'Response') : (ru ? 'Вход' : 'Input')}
                    <span className="ml-2 font-normal text-muted-foreground">
                        {[isReply ? meta?.restModel : meta?.restRole, meta?.restFinishReason].filter(Boolean).join(' · ')}
                    </span>
                </h4>
                {meta?.restError && <p role="alert" className="whitespace-pre-wrap break-words text-destructive">{meta.restError}</p>}
                {message.content.map((part, index) => part.type === 'text' && part.text
                    ? <pre key={index} className="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted p-3 text-xs">{part.text}</pre>
                    : part.type === 'image' && /^data:image\/(png|jpeg|webp);base64,/.test(part.image ?? '')
                        ? <img key={index} src={part.image} alt={ru ? 'Входное изображение' : 'Input image'} className="max-h-64 rounded-md" />
                        : null)}
            </section>;
        })}
    </div>;
}

export function useAgentHistory(projectID: number, agentID: string, runID: string | undefined, status: string | undefined, open: boolean) {
    const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agentID)}`;
    const [result, setResult] = useState<{base: string; runs: RestRun[]; total: number}>();
    const [error, setError] = useState<{base: string; message: string}>();
    const [refresh, setRefresh] = useState(0);

    useEffect(() => {
        const controller = new AbortController();
        setError(undefined);
        let timer: ReturnType<typeof setTimeout>;
        async function load() {
            try {
                const data = await apiRequest<{runs: RestRun[]; total: number}>(
                    `${base}/runs?include=images&includeChat=1&withTotal=1`, String, {signal: controller.signal});
                if (!controller.signal.aborted) {
                    setResult({...data, base});
                    setError(undefined);
                }
            } catch (cause) {
                if (!controller.signal.aborted) setError({base, message: String(cause)});
            }
            if (open && !controller.signal.aborted) timer = setTimeout(load, 2500);
        }
        void load();
        return () => {controller.abort(); clearTimeout(timer);};
    }, [base, refresh, runID, status, open]);

    return {
        base, runs: result?.base === base ? result.runs : undefined,
        total: result?.base === base ? result.total : undefined,
        runsError: error?.base === base ? error.message : undefined,
        refresh, reload: () => setRefresh(value => value + 1),
    };
}

export function AgentHistoryPanel({projectID, history, ru}: {
    projectID: number; history: ReturnType<typeof useAgentHistory>; ru: boolean;
}) {
    const {base, runs, runsError, refresh, reload} = history;
    const [openRun, setOpenRun] = useState<string>();

    return <section className="space-y-3 rounded-2xl border border-border bg-card p-5">
            <div className="flex items-center justify-between gap-3">
                <h3 className="font-semibold">{ru ? 'История запусков' : 'Run history'}</h3>
                <button className="rounded-xl border border-border px-3 py-2 text-sm hover:bg-accent"
                        onClick={reload}>{ru ? 'Обновить' : 'Refresh'}</button>
            </div>
            <p className="text-sm text-muted-foreground">{ru
                ? 'Последние 20 запусков, включая чат, Telegram, расписание, REST и генерацию изображений.'
                : 'The latest 20 runs, including chat, Telegram, schedules, REST, and image generation.'}</p>
            <AgentTasksPanel projectID={projectID} agentID={decodeURIComponent(base.split('/').pop()!)} ru={ru}/>
            {runsError && <p role="alert" className="text-sm text-destructive">{runsError}</p>}
            {!runsError && runs?.length === 0 && <p className="text-sm text-muted-foreground">
                {ru ? 'Запусков пока нет.' : 'No runs yet.'}
            </p>}
            {runs?.map(run => <div key={run.run_id} className="rounded-xl border border-border p-3 text-sm">
                <button type="button" className="flex w-full flex-wrap items-baseline justify-between gap-x-3 text-left"
                        aria-expanded={openRun === run.run_id}
                        onClick={() => setOpenRun(openRun === run.run_id ? undefined : run.run_id)}>
                    <span className="font-medium">
                        {run.source === 'delegation' ? (ru ? 'Поручение · ' : 'Delegation · ') : run.source === 'workflow' ? (ru ? 'Шаг сценария · ' : 'Workflow step · ') : run.source === 'telegram' ? 'Telegram · ' : run.source === 'image' ? (ru ? 'Изображение · ' : 'Image · ') : run.source === 'schedule' ? (ru ? 'По расписанию · ' : 'Scheduled · ') : run.source === 'chat' ? (ru ? 'Чат · ' : 'Chat · ') : 'REST · '}
                        {new Date(run.createdAt).toLocaleString(ru ? 'ru-RU' : 'en-US')}</span>
                    <span className="text-muted-foreground">{(ru
                        ? {running: 'В работе', partial: 'Выполнено частично', completed: 'Завершено', failed: 'Ошибка', canceled: 'Отменено'}
                        : {running: 'Running', partial: 'Partially completed', completed: 'Completed', failed: 'Failed', canceled: 'Canceled'})[run.status]}
                        {run.durationMs > 0 && ` · ${(run.durationMs / 1000).toLocaleString(ru ? 'ru-RU' : 'en-US', {maximumFractionDigits: 2})} ${ru ? 'с' : 's'}`}
                    </span>
                </button>
                {run.summary && <p className="mt-1 text-muted-foreground">
                    {agentRunSummaries(ru)[run.summary] ?? run.summary}
                </p>}
                {openRun === run.run_id && <div className="mt-3">
                    {(run.source === 'rest' || run.source === 'schedule') && <RunTranscript base={base} run={run} ru={ru} refresh={refresh} />}
                    <AgentRunDetails projectID={projectID} runID={run.run_id} ru={ru} />
                </div>}
            </div>)}
        </section>;
}

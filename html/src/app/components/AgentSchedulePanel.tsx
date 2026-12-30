import {useEffect, useState, type FormEvent} from 'react';
import {apiRequest} from '../utils/api';
import {AgentRunDetails} from './AgentRunDetails';

type Draft = {prompt: string; time_zone: string; once_at: string; cron: string; enabled: boolean};
type Schedule = Draft & {id: string; next_run: string | null; last_run: string | null; status: string; run_id?: string};
type Mode = 'once' | 'daily' | 'weekdays' | 'cron';

const button = 'rounded-lg border border-border px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'block w-full rounded-lg border border-border bg-background px-3 py-2 text-sm';
const newDraft = (): Draft => ({
    prompt: '', time_zone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
    once_at: '', cron: '', enabled: true,
});

export function AgentSchedulePanel({projectID, agentID, ru}: {projectID: number; agentID: string; ru: boolean}) {
    const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agentID)}/schedules`;
    const [rows, setRows] = useState<Schedule[]>();
    const [draft, setDraft] = useState(newDraft);
    const [mode, setMode] = useState<Mode>('once');
    const [repeatAt, setRepeatAt] = useState('09:00');
    const [editing, setEditing] = useState<string>();
    const [openRun, setOpenRun] = useState<string>();
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [revision, setRevision] = useState(0);
    const statuses: Record<string, string> = ru
        ? {running: 'В работе', partial: 'Выполнено частично', completed: 'Завершён', failed: 'Ошибка', skipped: 'Пропущен · проект на паузе', interrupted: 'Прерван'}
        : {running: 'Running', partial: 'Partially completed', completed: 'Completed', failed: 'Failed', skipped: 'Skipped · project paused', interrupted: 'Interrupted'};

    useEffect(() => {
        const controller = new AbortController();
        let pending = false;
        async function load() {
            if (pending) return;
            pending = true;
            try {
                const items = await apiRequest<Schedule[]>(base, String, {signal: controller.signal});
                if (!controller.signal.aborted) setRows(items);
            } catch (cause) {
                if (!controller.signal.aborted) setError((cause as Error).message);
            } finally {
                pending = false;
            }
        }
        void load();
        const timer = window.setInterval(load, 5000);
        return () => {
            controller.abort();
            window.clearInterval(timer);
        };
    }, [base, revision]);

    function reset() {
        setDraft(newDraft());
        setEditing(undefined);
        setMode('once');
    }

    async function mutate(id: string | undefined, method: string, payload?: Draft) {
        setBusy(true);
        setError('');
        try {
            await apiRequest(id ? `${base}/${id}` : base, String, {method, body: payload && JSON.stringify(payload)});
            if (method !== 'DELETE' || editing === id) reset();
            setRevision(current => current + 1);
        } catch (cause) {
            setError((cause as Error).message);
        } finally {
            setBusy(false);
        }
    }

    function edit(row: Schedule) {
        setEditing(row.id);
        setDraft({prompt: row.prompt, time_zone: row.time_zone, once_at: row.once_at, cron: row.cron, enabled: row.enabled});
        setMode(row.cron ? 'cron' : 'once');
    }

    function save(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const [hour, minute] = repeatAt.split(':').map(Number);
        const cron = mode === 'daily' || mode === 'weekdays'
            ? `${minute} ${hour} * * ${mode === 'weekdays' ? '1-5' : '*'}`
            : draft.cron;
        void mutate(editing, editing ? 'PUT' : 'POST', {
            ...draft, once_at: mode === 'once' ? draft.once_at : '', cron: mode === 'once' ? '' : cron,
        });
    }

    function format(date: string, zone: string) {
        return new Date(date).toLocaleString(ru ? 'ru-RU' : 'en-US', {timeZone: zone});
    }

    return <section className="space-y-4 rounded-2xl border border-border bg-card p-5">
        <h3 className="font-semibold">{ru ? 'Расписание агента' : 'Agent schedules'}</h3>
        <p className="text-sm text-muted-foreground">{ru
            ? 'Запуски используют модель из настроек API агента. Cavitate должен быть запущен.'
            : 'Runs use the model from the agent API settings. Cavitate must be running.'}</p>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        {rows?.map(row => <div key={row.id} className="space-y-2 rounded-lg border border-border p-3 text-sm">
            <p className="line-clamp-2 whitespace-pre-wrap break-words font-medium">{row.prompt}</p>
            <p>{row.cron || row.once_at.replace('T', ' ')} · {row.time_zone}</p>
            <p>{ru ? 'Следующий запуск' : 'Next run'} · {row.next_run
                ? format(row.next_run, row.time_zone)
                : (ru ? 'Выключено' : 'Disabled')}</p>
            {row.last_run && <p>{ru ? 'Последний запуск' : 'Last run'} · {format(row.last_run, row.time_zone)} · {statuses[row.status]}</p>}
            <div className="flex flex-wrap gap-2">
                <button className={button} disabled={busy} onClick={() => edit(row)}>{ru ? 'Изменить' : 'Edit'}</button>
                <button className={button} disabled={busy} onClick={() => {
                    if (window.confirm(ru ? 'Удалить расписание?' : 'Delete this schedule?')) void mutate(row.id, 'DELETE');
                }}>{ru ? 'Удалить' : 'Delete'}</button>
                {row.run_id && <button className={button} aria-expanded={openRun === row.run_id}
                    onClick={() => setOpenRun(openRun === row.run_id ? undefined : row.run_id)}>
                    {ru ? 'Подробности запуска' : 'Run details'}
                </button>}
            </div>
            {row.run_id && openRun === row.run_id && <AgentRunDetails key={row.run_id} projectID={projectID} runID={row.run_id} ru={ru}/>}
        </div>)}
        <form className="space-y-3" onSubmit={save}>
            <label className="block space-y-1 text-sm">
                <span>{ru ? 'Задача для агента' : 'Task for the agent'}</span>
                <textarea className={field} required maxLength={64000} value={draft.prompt}
                    onChange={event => setDraft({...draft, prompt: event.target.value})}/>
            </label>
            <div className="grid gap-3 sm:grid-cols-3">
                <label className="space-y-1 text-sm">
                    <span>{ru ? 'Повторение' : 'Repeat'}</span>
                    <select className={field} value={mode} onChange={event => setMode(event.target.value as Mode)}>
                        <option value="once">{ru ? 'Один раз' : 'Once'}</option>
                        <option value="daily">{ru ? 'Ежедневно' : 'Daily'}</option>
                        <option value="weekdays">{ru ? 'По будням' : 'Weekdays'}</option>
                        <option value="cron">Cron</option>
                    </select>
                </label>
                <label className="space-y-1 text-sm">
                    <span>{ru ? 'Часовой пояс' : 'Time zone'}</span>
                    <input className={field} required maxLength={100} placeholder="Asia/Almaty" value={draft.time_zone}
                        onChange={event => setDraft({...draft, time_zone: event.target.value})}/>
                </label>
                <label className="space-y-1 text-sm">
                    <span>{mode === 'cron' ? 'Cron' : (ru ? 'Время запуска' : 'Run time')}</span>
                    {mode === 'once' ? <input className={field} required type="datetime-local" value={draft.once_at}
                        onChange={event => setDraft({...draft, once_at: event.target.value})}/>
                    : mode === 'cron' ? <input className={field} required maxLength={128} placeholder="0 9 * * 1-5" value={draft.cron}
                        onChange={event => setDraft({...draft, cron: event.target.value})}/>
                    : <input className={field} required type="time" value={repeatAt} onChange={event => setRepeatAt(event.target.value)}/>}
                </label>
            </div>
            <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={draft.enabled} onChange={event => setDraft({...draft, enabled: event.target.checked})}/>
                {ru ? 'Расписание включено' : 'Schedule enabled'}
            </label>
            <div className="flex gap-2">
                <button className={button} disabled={busy}>{editing ? (ru ? 'Сохранить' : 'Save') : (ru ? 'Добавить расписание' : 'Add schedule')}</button>
                {editing && <button type="button" className={button} disabled={busy} onClick={reset}>{ru ? 'Отмена' : 'Cancel'}</button>}
            </div>
        </form>
    </section>;
}

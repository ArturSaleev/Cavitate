import {useEffect, useState} from 'react';
import {apiRequest} from '../utils/api';
import {agentRunSummaries} from './AgentRunDetails';
import type {RestRun} from './AgentHistoryPanel';

type AgentActivity = RestRun & {agentId: string; source: string};

export function useAgentActivity(projectID: number, enabled: boolean) {
    const [activity, setActivity] = useState<{projectID: number; runs?: AgentActivity[]; error?: string}>();
    useEffect(() => {
        if (!enabled) return;
        const controller = new AbortController();
        let timer: ReturnType<typeof setTimeout>;
        async function poll() {
            try {
                const result = await apiRequest<AgentActivity[]>(`/api/pro/ai/projects/${projectID}/office`, String, {signal: controller.signal});
                if (controller.signal.aborted) return;
                setActivity({projectID, runs: result});
            } catch (cause) {
                if (!controller.signal.aborted) setActivity({projectID, error: String(cause)});
            }
            if (!controller.signal.aborted) timer = setTimeout(poll, 2500);
        }
        void poll();
        return () => { controller.abort(); clearTimeout(timer); };
    }, [projectID, enabled]);

    return activity?.projectID === projectID ? activity : undefined;
}

export function agentActivityLabel(status: RestRun['status'] | undefined, ru: boolean) {
    const labels = ru
        ? {running: 'В работе', partial: 'Выполнено частично', completed: 'Завершено', failed: 'Ошибка', canceled: 'Отменено'}
        : {running: 'Running', partial: 'Partially completed', completed: 'Completed', failed: 'Failed', canceled: 'Canceled'};
    return status ? labels[status] : (ru ? 'Ожидает задачи' : 'Idle');
}

export const agentActivityColors = {
    running: 'bg-blue-500 motion-safe:animate-pulse',
    partial: 'bg-orange-500',
    completed: 'bg-emerald-500',
    failed: 'bg-red-500',
    canceled: 'bg-amber-500',
};

export function agentActivitySummary(run: AgentActivity, ru: boolean) {
    const source = run.source === 'image' ? (ru ? 'Генерация изображения' : 'Image generation') : (ru ? 'Запуск' : 'Run');
    const reason = run.summary ? agentRunSummaries(ru)[run.summary] : undefined;
    return [source, agentActivityLabel(run.status, ru), reason,
        new Date(run.createdAt).toLocaleString(ru ? 'ru-RU' : 'en-US')].filter(Boolean).join(' · ');
}

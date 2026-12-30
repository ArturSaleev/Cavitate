import {useEffect, useState} from 'react';
import {agentRunSummaries} from './AgentRunDetails';
import {AgentImageSettingsPanel, emptyImageSettings} from './AgentImageSettingsPanel';
import type {AgentImageSettings, ChatAgent} from './AgentChatTree';
import {apiRequest} from '../utils/api';

export function AgentModelSettings({agent, projectID, ru, onSave}: {projectID: number; agent: ChatAgent; ru: boolean; onSave: (connection: string, model: string, images: AgentImageSettings) => void}) {
    const [connections, setConnections] = useState<Array<{id: number; name: string}>>([]);
    const [models, setModels] = useState<string[]>([]);
    const [connection, setConnection] = useState(agent.settings?.apiConnection ?? '');
    const [model, setModel] = useState(agent.settings?.apiModel ?? '');
    const [images, setImages] = useState<AgentImageSettings>(agent.settings?.images ?? emptyImageSettings());
    useEffect(() => setImages(agent.settings?.images ?? emptyImageSettings()), [agent.id, agent.settings?.images?.enabled, agent.settings?.images?.connection, agent.settings?.images?.model, agent.settings?.images?.hostModel]);
    const [imagesValid, setImagesValid] = useState(!images.enabled);
    const imagesChanged = JSON.stringify(images) !== JSON.stringify(agent.settings?.images ?? emptyImageSettings());
    const canSave = (!!connection === !!model) && (!imagesChanged || (imagesValid && (!images.enabled || (!!images.connection && !!images.model)))) && (imagesChanged || connection !== (agent.settings?.apiConnection ?? '') || model !== (agent.settings?.apiModel ?? ''));
    const [error, setError] = useState('');
    const [readiness, setReadiness] = useState<{configured: boolean; issues: string[]}>();
    const [readinessError, setReadinessError] = useState('');
    const [check, setCheck] = useState(0);
    const [loading, setLoading] = useState(false);
    const field = 'w-full rounded-xl border border-border bg-background p-3 text-sm';
    useEffect(() => {
        const controller = new AbortController();
        void apiRequest<{connections: Array<{id: number; name: string}>}>('/api/pro/ai/connections', String, {signal: controller.signal})
            .then(result => {if (!controller.signal.aborted) setConnections(result.connections);})
            .catch(cause => {if (!controller.signal.aborted) setError(String(cause));});
        return () => controller.abort();
    }, []);
    useEffect(() => {
        setConnection(agent.settings?.apiConnection ?? ''); setModel(agent.settings?.apiModel ?? '');
    }, [agent.settings?.apiConnection, agent.settings?.apiModel]);
    useEffect(() => {
        const controller = new AbortController();
        setModels([]); setError(''); setLoading(false);
        if (!connection) return;
        setLoading(true);
        void apiRequest<string[]>(`/api/pro/ai/connections/${encodeURIComponent(connection)}/models`, String, {signal: controller.signal})
            .then(result => {if (!controller.signal.aborted) setModels(result);})
            .catch(cause => {if (!controller.signal.aborted) setError(String(cause));})
            .finally(() => {if (!controller.signal.aborted) setLoading(false);});
        return () => controller.abort();
    }, [connection]);
    useEffect(() => {
        const controller = new AbortController(); setReadiness(undefined); setReadinessError('');
        let retry: ReturnType<typeof setTimeout>;
        async function load(attempt = 0) {
            try {
                const result = await apiRequest<{configured: boolean; issues: string[]; connection: string; model: string}>(`/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agent.id)}/readiness`, String, {signal:controller.signal});
                if (controller.signal.aborted) return;
                if (result.connection !== (agent.settings?.apiConnection ?? '') || result.model !== (agent.settings?.apiModel ?? '')) {
                    if (attempt < 10) {retry = setTimeout(() => void load(attempt + 1), 300); return;}
                    setReadinessError(ru ? 'Сохранение настроек ещё не подтверждено. Проверьте снова.' : 'Settings have not finished saving. Check again.'); return;
                }
                setReadiness(result);
            } catch (cause) {if (!controller.signal.aborted) setReadinessError(String(cause));}
        }
        void load();
        return () => {controller.abort(); clearTimeout(retry);};
    }, [projectID, agent.id, agent.settings?.apiConnection, agent.settings?.apiModel, check, ru]);
    return <form className="space-y-4 rounded-2xl border border-border bg-card p-5" onSubmit={event => {event.preventDefault(); if (!canSave) return; onSave(connection, model, {...images, model: images.model.trim(), hostModel: images.hostModel.trim()});}}>
        <p className="text-sm text-muted-foreground">{ru ? 'Модель для Telegram, HTTP, расписаний и поручений. В обычном чате сохраняется собственный выбор модели. Ниже можно подключить модель изображений.' : 'Model for Telegram, HTTP, schedules and delegations. Regular chats retain their own model selection. Connect an image model below.'}</p>
        <div className="space-y-2 rounded-xl border border-border p-3 text-sm">
            <p>{ru ? 'Проверка настроек' : 'Configuration check'}: {readiness ? (readiness.configured ? (ru ? 'Настройки заполнены' : 'Configuration complete') : (ru ? 'Требуется настройка' : 'Configuration needed')) : (ru ? 'Проверка…' : 'Checking…')}</p>
            {readiness?.issues.map(issue => <p key={issue} className="text-destructive">{agentRunSummaries(ru)[issue] ?? ({workflow_not_configured: ru ? 'Выберите существующий сценарий.' : 'Select an existing workflow.', model_connection_missing: ru ? 'Сохранённое подключение модели не найдено.' : 'Saved model connection was not found.'} as Record<string,string>)[issue] ?? issue}</p>)}
            {readinessError && <p role="alert" className="text-destructive">{readinessError}</p>}
            <p className="text-xs text-muted-foreground">{ru ? 'Проверяются локальные настройки и папки. Авторизация и доступность модели у провайдера проверяются при запросе.' : 'Checks local settings and folders. Provider authorization and model availability are checked when making a request.'}</p>
            <button type="button" className="underline" onClick={() => setCheck(value => value + 1)}>{ru ? 'Проверить снова' : 'Check again'}</button>
        </div>
        <label className="grid gap-2 text-sm">{ru ? 'Подключение' : 'Connection'}<select className={field} value={connection} onChange={event => {setConnection(event.target.value); setModel('');}}>
            <option value="">{ru ? 'Выберите подключение' : 'Select connection'}</option>
            {connection && !connections.some(item => String(item.id) === connection) && <option value={connection}>{ru ? 'Сохранённое подключение' : 'Saved connection'} · {connection}</option>}
            {connections.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select></label>
        <label className="grid gap-2 text-sm">{ru ? 'Модель' : 'Model'}<select className={field} value={model} disabled={!connection || loading} onChange={event => setModel(event.target.value)}>
            <option value="">{loading ? (ru ? 'Загрузка…' : 'Loading…') : (ru ? 'Выберите модель' : 'Select model')}</option>
            {[...new Set([...(model ? [model] : []), ...models])].map(item => <option key={item}>{item}</option>)}
        </select></label>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <AgentImageSettingsPanel value={images} ru={ru} onChange={setImages} onValidityChange={setImagesValid}/>
        <button className="rounded-xl border border-border px-4 py-2 text-sm disabled:opacity-50" disabled={!canSave}>{ru ? 'Сохранить настройки моделей' : 'Save model settings'}</button>
    </form>;
}

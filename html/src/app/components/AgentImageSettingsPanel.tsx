import {useEffect, useState} from 'react';
import type {AgentImageSettings} from './AgentChatTree';
import {apiRequest} from '../utils/api';

type Connection = {id: number; name: string; provider?: string; base_url?: string};
export const emptyImageSettings = (): AgentImageSettings => ({enabled: false, connection: '', model: '', hostModel: ''});
const field = 'w-full rounded-xl border border-border bg-background px-3 py-2 text-sm';
const button = 'rounded-xl border border-border px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const googleBase = 'https://generativelanguage.googleapis.com/v1beta/openai';

// Part of the agent model form: one save updates text and image settings together.
export function AgentImageSettingsPanel({value: draft, ru, onChange, onValidityChange}: {
    value: AgentImageSettings; ru: boolean; onChange: (settings: AgentImageSettings) => void; onValidityChange: (valid: boolean) => void;
}) {
    const [connections, setConnections] = useState<Connection[]>([]);
    const [error, setError] = useState('');
    const [adding, setAdding] = useState(false);
    const [provider, setProvider] = useState('google');
    const [name, setName] = useState('');
    const [key, setKey] = useState('');
    const [busy, setBusy] = useState(false);
    const [catalog, setCatalog] = useState<{connection: string; models: string[]; host_models: string[]; source: string}>();
    const [catalogError, setCatalogError] = useState('');
    const [loadingModels, setLoadingModels] = useState(false);
    const [refresh, setRefresh] = useState(0);
    useEffect(() => {
        setCatalog(undefined); setCatalogError(''); setLoadingModels(false);
        if (!draft.enabled || !draft.connection) return;
        const controller = new AbortController();
        setLoadingModels(true);
        void apiRequest<{models: string[]; host_models: string[]; source: string}>(
            `/api/pro/ai/connections/${encodeURIComponent(draft.connection)}/image-models`,
            () => ru ? 'Не удалось загрузить модели. Проверьте подключение и повторите.' : 'Could not load models. Check the connection and try again.',
            {signal: controller.signal},
        ).then(result => {if (!controller.signal.aborted) setCatalog({...result, connection: draft.connection});})
            .catch(() => {if (!controller.signal.aborted) setCatalogError(ru ? 'Не удалось загрузить модели. Проверьте подключение и повторите.' : 'Could not load models. Check the connection and try again.');})
            .finally(() => {if (!controller.signal.aborted) setLoadingModels(false);});
        return () => controller.abort();
    }, [draft.enabled, draft.connection, refresh, ru]);
    const models = catalog?.connection === draft.connection ? catalog.models : [];
    const hosts = catalog?.connection === draft.connection ? catalog.host_models : [];
    const valid = !draft.enabled || (!!draft.connection && models.includes(draft.model) && (!draft.hostModel || hosts.includes(draft.hostModel)));
    useEffect(() => onValidityChange(valid), [valid, onValidityChange]);
    useEffect(() => {
        const controller = new AbortController();
        apiRequest<{connections: Connection[]}>('/api/pro/ai/connections', String, {signal: controller.signal})
            .then(result => {if (!controller.signal.aborted) setConnections(result.connections);})
            .catch(cause => {if (!controller.signal.aborted) setError(String(cause));});
        return () => controller.abort();
    }, []);
    const compatible = connections.filter(item => !item.provider || item.provider === 'codex');
    const selected = compatible.find(item => String(item.id) === draft.connection);
    async function addConnection() {
        setBusy(true); setError('');
        try {
            const created = await apiRequest<Connection>('/api/pro/ai/connections', String, {
                method: 'POST', body: JSON.stringify({name: name.trim() || (provider === 'google' ? 'Google Gemini' : 'OpenAI'),
                    base_url: provider === 'google' ? googleBase : 'https://api.openai.com/v1', api_key: key.trim()}),
            });
            setConnections(current => [...current, created]);
            onChange({...draft, connection: String(created.id), model: '', hostModel: ''});
            setKey(''); setName(''); setAdding(false);
        } catch (cause) {setError(String(cause));} finally {setBusy(false);}
    }
    return <fieldset className="space-y-4 border-t border-border pt-5">
        <legend className="pt-5 font-semibold">{ru ? 'Изображения' : 'Images'}</legend>
        <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={draft.enabled} onChange={event => onChange({...draft, enabled: event.target.checked})}/>
            {ru ? 'Разрешить агенту создавать изображения' : 'Allow the agent to generate images'}
        </label>
        <p className="text-sm text-muted-foreground">{ru
            ? 'Основная модель вызывает инструмент рисования. Выберите подключение и модель, которая создаёт изображения.'
            : 'The main model calls the image tool. Choose a connection and the model that generates images.'}</p>
        {draft.enabled && <>
            <label className="grid gap-2 text-sm">
                {ru ? 'Подключение изображений' : 'Image connection'}
                <select className={field} required value={draft.connection} onChange={event => onChange({...draft, connection: event.target.value, hostModel: '', model: ''})}>
                    <option value="">{ru ? 'Выберите подключение' : 'Select a connection'}</option>
                    {draft.connection && !selected && <option value={draft.connection} disabled>{ru ? 'Подключение недоступно — выберите другое' : 'Connection unavailable — select another'}</option>}
                    {compatible.map(item => <option key={item.id} value={item.id}>{item.name}{item.provider === 'codex' ? ' · Codex OAuth' : ''}</option>)}
                </select>
            </label>
            <button type="button" className={button} aria-expanded={adding} onClick={() => {setAdding(!adding); setKey('');}}>
                {adding ? (ru ? 'Отмена' : 'Cancel') : (ru ? 'Добавить API-подключение' : 'Add API connection')}
            </button>
            {adding && <div className="space-y-3">
                <label className="grid gap-2 text-sm">{ru ? 'Провайдер' : 'Provider'}<select className={field} value={provider} onChange={event => setProvider(event.target.value)}>
                    <option value="google">Google Gemini · Nano Banana</option><option value="openai">OpenAI</option>
                </select></label>
                <label className="grid gap-2 text-sm">{ru ? 'Название подключения (необязательно)' : 'Connection name (optional)'}<input className={field} maxLength={100} value={name} onChange={event => setName(event.target.value)}/></label>
                <label className="grid gap-2 text-sm">API key<input className={field} type="password" autoComplete="new-password" value={key} onChange={event => setKey(event.target.value)}/></label>
                <button type="button" className={button} disabled={busy || !key.trim()} onClick={() => void addConnection()}>{busy ? (ru ? 'Подключение…' : 'Connecting…') : (ru ? 'Добавить подключение' : 'Add connection')}</button>
            </div>}
            <label className="grid gap-2 text-sm">
                {ru ? 'Модель изображений' : 'Image model'}
                <select className={field} required value={draft.model} disabled={!draft.connection || loadingModels || models.length === 0}
                    onChange={event => onChange({...draft, model: event.target.value})}>
                    <option value="">{loadingModels ? (ru ? 'Загрузка моделей…' : 'Loading models…') : (ru ? 'Выберите модель изображений' : 'Select an image model')}</option>
                    {draft.model && !models.includes(draft.model) && <option value={draft.model} disabled>{draft.model} · {loadingModels ? (ru ? 'Проверяется…' : 'Checking…') : (ru ? 'Нет в загруженном списке' : 'Not in the loaded catalog')}</option>}
                    {models.map(model => <option key={model} value={model}>{model}</option>)}
                </select>
                {catalog?.source === 'integration' && <span className="text-xs text-muted-foreground">{ru ? 'Codex не перечисляет модели изображений в API. Здесь показаны модели, поддерживаемые интеграцией; доступ аккаунта проверяется при генерации.' : 'Codex does not list image models in its API. These models are supported by the integration; account access is checked during generation.'}</span>}
                {catalog && models.length === 0 && <span role="status" className="text-sm text-muted-foreground">{ru ? 'Подключение не сообщило модели генерации изображений. Выберите другое подключение или обновите список.' : 'The connection did not report image generation models. Select another connection or refresh the list.'}</span>}
                {catalogError && <span role="alert" className="text-sm text-destructive">{catalogError}</span>}

            </label>
            {draft.connection && <button type="button" className={button} disabled={loadingModels} onClick={() => setRefresh(value => value + 1)}>{ru ? 'Обновить список моделей' : 'Refresh models'}</button>}
            {selected?.provider === 'codex' && <details className="text-sm">
                <summary className="cursor-pointer">{ru ? 'Дополнительно для Codex OAuth' : 'Advanced Codex OAuth settings'}</summary>
                <label className="mt-3 grid gap-2">{ru ? 'Техническая модель (автоматически)' : 'Technical host model (automatic)'}
                    <select className={field} value={draft.hostModel} disabled={loadingModels || !catalog} onChange={event => onChange({...draft, hostModel: event.target.value})}>
                        <option value="">{ru ? 'Автоматически' : 'Automatic'}</option>
                        {draft.hostModel && !hosts.includes(draft.hostModel) && <option value={draft.hostModel} disabled>{draft.hostModel} · {ru ? 'Нет в загруженном списке' : 'Not in the loaded catalog'}</option>}
                        {hosts.map(model => <option key={model} value={model}>{model}</option>)}
                    </select>
                    <span className="text-xs text-muted-foreground">{ru ? 'Автоматический выбор подходит по умолчанию. При необходимости выберите другую модель из каталога Codex.' : 'Use automatic selection by default. If needed, choose another model from the Codex catalog.'}</span>
                </label>
            </details>}
        </>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </fieldset>;
}

import {TelegramAccess} from './TelegramAccess';
import { useEffect, useState } from 'react';
import {TelegramDiagnostics} from './TelegramDiagnostics';
import {ProjectFunnelPanel} from './ProjectFunnelPanel';
import { apiRequest } from '../utils/api';
import type { Language } from '../i18n';

const catalogURL = '/api/pro/ai/plugins';
const button = 'rounded-lg border border-border px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'w-full rounded-lg border border-border bg-background px-3 py-2 text-sm';
type Entry = { id: string; name: string; description: Record<string, string>; installed: boolean };
type Connection = { id: string; name: string; plugin: string; webhookStatus?: string; webhookURL?: string };
type Connections = { connections: Connection[]; presets: Connection[] };

export function WorkflowPluginMarket({ language }: { language: Language }) {
  const ru = language === 'ru';
  const [catalog, setCatalog] = useState<Entry[]>([]);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const load = () => apiRequest<Entry[]>(catalogURL, String).then(setCatalog);
  useEffect(() => { void load().catch(error => setError(error.message)); }, []);
  return <div className="space-y-4 p-6">
    <h1 className="text-xl font-semibold">{ru ? 'Плагины' : 'Plugins'}</h1>
    {error && <p role="alert" className="text-destructive">{error}</p>}
    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      {catalog.map(entry => <article key={entry.id} className="space-y-3 rounded-xl border border-border bg-card p-4">
        <h2 className="font-medium">{entry.name}</h2>
        <p className="text-sm text-muted-foreground">{entry.description[language] ?? entry.description.en}</p>
        <button className={button} disabled={entry.installed || !!busy} onClick={async () => {
          setBusy(entry.id);
          setError('');
          try {
            await apiRequest(`${catalogURL}/${entry.id}`, String, { method: 'POST' });
            await load();
          } catch (error) { setError(String(error)); }
          finally { setBusy(''); }
        }}>{entry.installed ? (ru ? 'Установлен' : 'Installed') : (ru ? 'Установить' : 'Install')}</button>
      </article>)}
    </div>
  </div>;
}

export function AgentWorkflowPlugins({ projectID, agentID, language }: {
  projectID: number; agentID: string; language: Language;
}) {
  const ru = language === 'ru';
  const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agentID)}`;
  const [catalog, setCatalog] = useState<Entry[]>([]);
  const [data, setData] = useState<Connections>({ connections: [], presets: [] });
  const [draft, setDraft] = useState({ id: '', name: '', plugin: '', token: '', endpoint: '', presetId: '' });
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [presetName, setPresetName] = useState('');
  const [presetSource, setPresetSource] = useState('');
  const load = () => apiRequest<Connections>(`${base}/plugins`, String).then(setData);
  useEffect(() => {
    void Promise.all([load(), apiRequest<Entry[]>(catalogURL, String).then(setCatalog)]).catch(error => setError(error.message));
  }, [base]);
  const reset = () => setDraft({ id: '', name: '', plugin: '', token: '', endpoint: '', presetId: '' });
  async function submit(method: string, payload?: object, id?: string) {
    setBusy(true);
    setError('');
    try {
      await apiRequest(`${base}/plugins${id ? '/' + id : ''}`, String, { method, body: payload && JSON.stringify(payload) });
      await load();
      return true;
    } catch (error) { setError(String(error)); return false; }
    finally { setBusy(false); }
  }
  const installed = catalog.filter(entry => entry.installed);
  return <div className="space-y-4">
    <ProjectFunnelPanel key={projectID} projectID={projectID} ru={ru} onChanged={load}/>
    {error && <p role="alert" className="text-destructive">{error}</p>}
    {data.connections.map(connection => <div key={connection.id} className="space-y-2 rounded-xl border border-border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="mr-auto">{catalog.find(entry => entry.id === connection.plugin)?.name ?? connection.plugin} · {connection.name}</span>
        <button className={button} disabled={busy} onClick={() => setDraft({ ...connection, token: '', endpoint: '', presetId: '' })}>{ru ? 'Настроить' : 'Configure'}</button>
        <button className={button} disabled={busy} onClick={() => { setPresetSource(connection.id); setPresetName(connection.name); }}>{ru ? 'Сохранить для переиспользования' : 'Save for reuse'}</button>
        <button className={button} disabled={busy} onClick={async () => {
          if (await submit('DELETE', undefined, connection.id) && draft.id === connection.id) reset();
        }}>{ru ? 'Отключить' : 'Disconnect'}</button>
      </div>
      {connection.plugin === 'telegram' && <div className="space-y-1 text-sm">
        <p role="status" className={connection.webhookStatus === 'registered' ? 'text-muted-foreground' : 'text-warning'}>{
          connection.webhookStatus === 'registered'
            ? (ru ? 'Вебхук зарегистрирован. Сообщения поступают этому агенту; ответы отправляются в Telegram автоматически.' : 'Webhook registered. Messages go to this agent; replies return to Telegram automatically.')
            : connection.webhookStatus === 'requires_https'
              ? (ru ? 'Подключение сохранено. Включите Funnel проекта выше — вебхук зарегистрируется автоматически. Или настройте собственный публичный HTTPS-адрес и повторите регистрацию.' : 'Connection saved. Enable the project Funnel above to register the webhook automatically, or configure your own public HTTPS URL and retry registration.')
              : connection.webhookStatus === 'requires_token'
                ? (ru ? 'Введите токен бота в настройках подключения.' : 'Enter the bot token in connection settings.')
                : connection.webhookStatus === 'failed'
                  ? (ru ? 'Подключение сохранено, но Telegram не подтвердил регистрацию вебхука. Проверьте токен, публичный адрес и доступ к Telegram.' : 'Connection saved, but Telegram did not confirm webhook registration. Check the token, public URL and access to Telegram.')
                  : (ru ? 'Вебхук ещё не зарегистрирован автоматически.' : 'The webhook has not been registered automatically yet.')
        }</p>
        {connection.webhookURL && <code className="block break-all text-xs text-muted-foreground">{connection.webhookURL}</code>}
        <button type="button" className={button} disabled={busy} onClick={() => void submit('PUT', {name: connection.name}, connection.id)}>
          {ru ? 'Повторить регистрацию' : 'Retry registration'}
        </button>
        <TelegramAccess base={base} connectionID={connection.id} ru={ru}/>
        <TelegramDiagnostics base={base} connectionID={connection.id} ru={ru}/>
      </div>}
      {presetSource === connection.id && <form className="flex gap-2" onSubmit={async event => {
        event.preventDefault();
        if (await submit('POST', { name: presetName, saveFrom: connection.id })) setPresetSource('');
      }}>
        <input className={field} required aria-label={ru ? 'Название шаблона' : 'Preset name'} value={presetName} onChange={event => setPresetName(event.target.value)} />
        <button className={button} disabled={busy}>{ru ? 'Сохранить шаблон' : 'Save preset'}</button>
        <button className={button} type="button" onClick={() => setPresetSource('')}>{ru ? 'Отмена' : 'Cancel'}</button>
      </form>}
    </div>)}
    {installed.length === 0 ? <p className="text-sm text-muted-foreground">{ru ? 'Установите плагин на странице «Плагины».' : 'Install a plugin from the Plugins page.'}</p> :
      <form className="space-y-3 rounded-xl border border-border p-3" onSubmit={async event => {
        event.preventDefault();
        const {name, plugin, token, endpoint, presetId} = draft;
        if (await submit(draft.id ? 'PUT' : 'POST', {name, plugin, token, endpoint, presetId}, draft.id)) reset();
      }}>
        {!draft.id && data.presets.length > 0 && <label className="block text-sm">{ru ? 'Шаблон настроек' : 'Settings preset'}
          <select className={field} value={draft.presetId} onChange={event => {
            const preset = data.presets.find(item => item.id === event.target.value);
            setDraft({ id: '', plugin: preset?.plugin ?? '', name: preset?.name ?? '', presetId: preset?.id ?? '', token: '', endpoint: '' });
          }}><option value="">{ru ? 'Новое подключение' : 'New connection'}</option>
            {data.presets.map(preset => <option value={preset.id} key={preset.id}>{preset.name} · {preset.plugin}</option>)}
          </select>
        </label>}
        <label className="block text-sm">{ru ? 'Плагин' : 'Plugin'}
          <select className={field} required disabled={!!draft.id || !!draft.presetId} value={draft.plugin}
            onChange={event => setDraft({ ...draft, plugin: event.target.value })}>
            <option value="">{ru ? 'Выберите плагин' : 'Select a plugin'}</option>
            {installed.map(entry => <option value={entry.id} key={entry.id}>{entry.name}</option>)}
          </select>
        </label>
        <label className="block text-sm">{ru ? 'Название подключения' : 'Connection name'}
          <input className={field} required maxLength={128} value={draft.name} onChange={event => setDraft({ ...draft, name: event.target.value })} />
        </label>
        {draft.plugin === 'telegram' && <>
          <label className="block text-sm">{ru ? 'Токен бота' : 'Bot token'}
            <input className={field} type="password" autoComplete="new-password" required={!draft.id && !draft.presetId} value={draft.token}
              onChange={event => setDraft({ ...draft, token: event.target.value })} />
          </label>
          <p className="text-xs text-muted-foreground">{ru
            ? 'Секрет и вебхук настраиваются автоматически. Сообщения обрабатывает этот агент в выбранном режиме работы. Ответ отправляется обратно в Telegram. Для входящих сообщений нужен Funnel или публичный HTTPS-адрес.'
            : 'Secret and webhook setup is automatic. This agent processes messages in its selected execution mode and replies to Telegram. Incoming messages require Funnel or public HTTPS.'}</p>
        </>}
        {draft.plugin === 'http' && <label className="block text-sm">{ru ? 'URL обработчика' : 'Handler URL'}
          <input className={field} type="url" required={!draft.id && !draft.presetId} value={draft.endpoint}
            onChange={event => setDraft({ ...draft, endpoint: event.target.value })} />
        </label>}
        {(draft.id || draft.presetId) && <p className="text-xs text-muted-foreground">{ru ? 'Пустые поля сохраняют прежние значения.' : 'Blank fields keep the existing values.'}</p>}
        <button className={button} disabled={busy || !draft.plugin}>{draft.id ? (ru ? 'Сохранить' : 'Save') : (ru ? 'Подключить' : 'Connect')}</button>
        {draft.id && <button className={button} type="button" onClick={reset}>{ru ? 'Отмена' : 'Cancel'}</button>}
      </form>}
  </div>;
}

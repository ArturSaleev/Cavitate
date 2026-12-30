import {useEffect, useState} from 'react';
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger} from './ui/dialog';
import {apiRequest} from '../utils/api';

type Delivery = {id: number; stage: string; httpStatus: number; workflowId?: string; runId?: string; createdAt: string; updatedAt: string};
type Diagnostic = {executionMode?: string; modelReady?: boolean; automaticReply?: boolean; deliveries: Delivery[]; workflows: string[]; hasReplyStep: boolean; remote: {status: string; username?: string; webhookMatches: boolean; hasWebhook: boolean; pending: number; lastErrorAt?: number; lastError?: string}};
const button = 'rounded-lg border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';

export function TelegramDiagnostics({base, connectionID, ru}: {base: string; connectionID: string; ru: boolean}) {
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<Diagnostic>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const endpoint = `${base}/plugins/${encodeURIComponent(connectionID)}/telegram-diagnostics`;
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setError(''); setData(undefined);
    void apiRequest<Diagnostic>(endpoint, String, {signal: controller.signal}).then(setData)
      .catch(cause => {if (!controller.signal.aborted) setError(cause.message);});
    return () => controller.abort();
  }, [open, endpoint]);
  async function refresh(remote = false) {
    setBusy(true); setError('');
    try {setData(await apiRequest<Diagnostic>(`${endpoint}${remote ? '?check=1' : ''}`, String));}
    catch (cause) {setError(String(cause));} finally {setBusy(false);}
  }
  const stages: Record<string, string> = ru ? {
    auth_success:'Доступ выдан', auth_failed:'Код неверен или истёк', access_denied:'Нет доступа', already_authorized:'Уже подключён',
    agent_running: 'Агент обрабатывает сообщение', agent_failed: 'Ошибка агента — проверьте модель и историю запусков', agent_interrupted: 'Предыдущее выполнение прервано — отправьте сообщение заново', reply_failed: 'Ответ готов, но Telegram не принял отправку; доставка будет повторена', received: 'Запрос дошёл до Cavitate', secret_rejected: 'Секрет вебхука не совпал', no_workflow: 'Сообщение дошло, но сценарий не назначен',
    ambiguous_workflow: 'Одно подключение выбрано в нескольких сценариях', invalid_update: 'Некорректный формат обновления Telegram', ignored: 'Обновление пропущено: нет текста или сообщение от бота',
    project_paused: 'Проект приостановлен', workflow_selected: 'Сценарий выбран', workflow_started: 'Сценарий запущен', duplicate: 'Повторная доставка: запуск уже существует',
    request_rejected: 'Обработчик отклонил запрос', workflow_failed: 'Ошибка выполнения — откройте журнал сценария', completed_no_reply: 'Сценарий выполнен без отправки ответа в Telegram', reply_sent: 'Ответ отправлен в Telegram',
  } : {
    auth_success:'Access granted', auth_failed:'Invalid or expired code', access_denied:'Access denied', already_authorized:'Already connected',
    agent_running: 'Agent is processing the message', agent_failed: 'Agent failed — check its model and run history', agent_interrupted: 'Previous execution interrupted — send a new message', reply_failed: 'Reply is ready but Telegram rejected delivery; delivery will retry', received: 'Request reached Cavitate', secret_rejected: 'Webhook secret mismatch', no_workflow: 'Request received, but no workflow is assigned',
    ambiguous_workflow: 'Connection selected in multiple workflows', invalid_update: 'Invalid Telegram update format', ignored: 'Ignored: no text or sent by a bot',
    project_paused: 'Project paused', workflow_selected: 'Workflow selected', workflow_started: 'Workflow started', duplicate: 'Duplicate delivery: run already exists',
    request_rejected: 'Receiver rejected the request', workflow_failed: 'Workflow failed — open workflow run history', completed_no_reply: 'Workflow completed without sending a Telegram reply', reply_sent: 'Reply sent to Telegram',
  };
  const remoteErrors: Record<string, string> = ru ? {http_401: 'Cavitate отклоняет секрет вебхука (401). Повторите регистрацию.', http_404: 'Адрес обработчика не найден (404). Проверьте Funnel и повторите регистрацию.', http_409: 'Обработчик возвращает 409. Проверьте назначение сценария и состояние проекта.', http_502: 'Прокси не может связаться с Cavitate (502).', http_503: 'Обработчик недоступен (503).', http_500: 'Ошибка обработчика (500).', tls: 'Ошибка HTTPS или сертификата.', timeout: 'Telegram не дождался ответа обработчика.', connection: 'Telegram не может подключиться к обработчику.', other: 'Telegram сообщает об ошибке доставки.'}
    : {http_401: 'Webhook secret rejected (401). Retry registration.', http_404: 'Receiver not found (404). Check Funnel and retry registration.', http_409: 'Receiver returned 409. Check workflow assignment and project state.', http_502: 'Proxy cannot reach Cavitate (502).', http_503: 'Receiver unavailable (503).', http_500: 'Receiver error (500).', tls: 'HTTPS or certificate error.', timeout: 'Telegram timed out waiting for the receiver.', connection: 'Telegram cannot connect to the receiver.', other: 'Telegram reports a delivery error.'};
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild><button type="button" className={button}>{ru ? 'Диагностика и журнал' : 'Diagnostics and log'}</button></DialogTrigger>
    <DialogContent className="sm:max-w-3xl">
      <DialogHeader><DialogTitle>{ru ? 'Доставка Telegram' : 'Telegram delivery'}</DialogTitle>
        <DialogDescription>{ru ? 'Здесь видно, дошёл ли запрос до Cavitate и что произошло дальше. Тексты сообщений, токены и секреты не записываются.' : 'See whether a request reached Cavitate and what happened next. Message texts, tokens and secrets are not logged.'}</DialogDescription>
      </DialogHeader>
      <div className="flex flex-wrap gap-2">
        <button className={button} disabled={busy} onClick={() => void refresh()}>{ru ? 'Обновить журнал' : 'Refresh log'}</button>
        <button className={button} disabled={busy} onClick={() => void refresh(true)}>{busy ? (ru ? 'Проверка…' : 'Checking…') : (ru ? 'Проверить Telegram' : 'Check Telegram')}</button>
      </div>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {data && <>
        <div className="space-y-2 rounded-xl border border-border p-3 text-sm">
          {data.executionMode === 'workflow'
            ? <p className={data.workflows.length ? '' : 'text-warning'}>{data.workflows.length ? (ru ? 'Агент выполняет выбранный сценарий.' : 'Agent runs its selected workflow.') : (ru ? 'Выбран режим сценария, но сценарий не назначен или удалён. Проверьте «Режим работы».' : 'Workflow mode is selected but its workflow is missing. Check execution mode.')}</p>
            : <p>{ru ? 'Обычный агент: сценарий не требуется.' : 'Normal agent: no workflow is required.'}</p>}
          {data.executionMode !== 'workflow' && !data.modelReady && <p className="text-warning">{ru ? 'Выберите подключение и модель агента в настройках REST API — они используются внешними каналами.' : 'Select the agent connection and model in REST API settings; external channels use them.'}</p>}
          <p>{ru ? 'Ответ возвращается в исходный канал автоматически. Блок отправки Telegram в сценарии не нужен.' : 'Replies return to the originating channel automatically. A Telegram send step is not required.'}</p>
          {data.remote.username && <p>{ru ? 'Проверяемый бот:' : 'Checked bot:'} <strong>@{data.remote.username}</strong></p>}
          {data.remote.status === 'checked' && <>
            <p>{!data.remote.hasWebhook ? (ru ? 'В Telegram вебхук не установлен.' : 'No webhook is registered in Telegram.') : data.remote.webhookMatches ? (ru ? 'Telegram настроен на вебхук этого подключения.' : 'Telegram points to this connection’s webhook.') : (ru ? 'В Telegram указан другой адрес вебхука. Повторите регистрацию.' : 'Telegram points to a different webhook URL. Retry registration.')}</p>
            <p>{ru ? 'Ожидают доставки:' : 'Pending deliveries:'} {data.remote.pending}</p>
            {data.remote.lastError && <p className="text-warning">{remoteErrors[data.remote.lastError] ?? remoteErrors.other}{data.remote.lastErrorAt ? ` · ${new Date(data.remote.lastErrorAt * 1000).toLocaleString()}` : ''}</p>}
          </>}
          {data.remote.status === 'unavailable' && <p className="text-warning">{ru ? 'Не удалось проверить бота у Telegram. Проверьте токен и доступ к api.telegram.org.' : 'Cannot check the bot with Telegram. Check the token and access to api.telegram.org.'}</p>}
          {data.remote.status === 'requires_token' && <p className="text-warning">{ru ? 'В подключении отсутствует корректный токен бота.' : 'The connection has no valid bot token.'}</p>}
        </div>
        {data.deliveries.length === 0 && <p className="text-sm text-muted-foreground">{ru ? 'В журнале пока нет входящих запросов. После обновления приложения отправьте /start боту и нажмите «Обновить журнал». Пустой журнал не доказывает отсутствие более ранних сообщений.' : 'No incoming requests logged yet. After updating the application, send /start to the bot and refresh. An empty log says nothing about earlier deliveries.'}</p>}
        <div className="space-y-2">{data.deliveries.map(event => <div key={event.id} className="space-y-1 rounded-xl border border-border p-3 text-sm">
          <p className="font-medium">{stages[event.stage] ?? event.stage}</p>
          <p className="text-xs text-muted-foreground">{new Date(event.createdAt).toLocaleString()}{event.httpStatus ? ` · HTTP ${event.httpStatus}` : ''}</p>
          {event.runId && <code className="block break-all text-xs">{ru ? 'Запуск: ' : 'Run: '}{event.runId}</code>}
        </div>)}</div>
      </>}
    </DialogContent>
  </Dialog>;
}

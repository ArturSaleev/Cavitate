import { useEffect, useState } from 'react';
import { apiRequest } from '../utils/api';

type Status = 'running' | 'partial' | 'completed' | 'failed' | 'canceled';
type Step = {
  kind: string; name: string; status: Status; durationMs: number; summary?: string; run_id?: string;
  exitCode?: number; resultItems?: number;
};
type Run = {
  agentName: string; status: Status; durationMs: number; summary?: string; steps: Step[];
};

export function agentRunSummaries(ru: boolean): Record<string, string> {
  return ru ? {
    telegram_report_failed: 'Не удалось доставить отчёт владельцу в Telegram.',
    schedule_report_invalid: 'Агент не вернул корректный отчёт.',
    file_changed: 'Файл изменился после чтения. Нужно прочитать актуальную версию перед правкой.',
    folder_unavailable: 'Назначенная папка недоступна на компьютере Cavitate.',
    folder_access_denied: 'У агента нет необходимого доступа к папке.',
    model_connection_missing: 'Сохранённое подключение модели не найдено. Выберите доступное подключение.',
    model_not_configured: 'Не выбраны подключение и модель агента. Откройте Настройки → Модель агента.',
    provider_auth_failed: 'Провайдер отклонил авторизацию. Проверьте подключение модели.',
    provider_rate_limited: 'Провайдер ограничил частоту запросов. Повторите позже.',
    project_unavailable: 'Проект приостановлен или недоступен.',
    image_failed: 'Не удалось сгенерировать изображение',
    unassigned_tool: 'Инструмент не назначен агенту', invalid_arguments: 'Некорректные аргументы',
    invalid_output: 'Результат превышает лимит или имеет неподдерживаемый формат',
    tool_retry_blocked: 'Повтор заблокирован после трёх ошибок с теми же аргументами',
    tool_no_progress: 'Инструменты трижды вернули те же результаты',
    tool_time_budget: 'Время на вызовы инструментов исчерпано',
    tool_context_budget: 'Исчерпан допустимый объём контекста инструментов',
    tool_failed: 'Исполнитель вернул ошибку', result_returned: 'Результат передан агенту',
    chat_connection_closed: 'Соединение с чатом закрылось до ответа',
    provider_tool_round_failed: 'Модель не завершила очередной шаг с инструментами',
    empty_response: 'Модель завершила запрос без ответа',
    request_failed: 'Запрос к модели завершился ошибкой', incomplete: 'Поток ответа прервался',
    timeout: 'Истекло время ожидания', canceled: 'Выполнение отменено', interrupted: 'Выполнение прервано',
  } : {
    telegram_report_failed: 'Could not deliver the report to the Telegram owner.',
    schedule_report_invalid: 'The agent did not return a valid report.',
    file_changed: 'File changed after reading. Read the current version before editing.',
    folder_unavailable: 'Assigned folder is unavailable on the Cavitate host.',
    folder_access_denied: 'Agent lacks the required folder permission.',
    model_connection_missing: 'Saved model connection was not found. Select an available connection.',
    model_not_configured: 'Agent connection and model are missing. Open Settings → Agent model.',
    provider_auth_failed: 'Provider authorization failed. Check the model connection.',
    provider_rate_limited: 'Provider rate limit reached. Retry later.',
    project_unavailable: 'Project is paused or unavailable.',
    image_failed: 'Image generation failed',
    unassigned_tool: 'Tool is not assigned to this agent', invalid_arguments: 'Invalid tool arguments',
    invalid_output: 'Output exceeded the limit or had an unsupported format',
    tool_retry_blocked: 'Retry blocked after three failures with the same arguments',
    tool_no_progress: 'Tools returned the same results in three consecutive rounds',
    tool_time_budget: 'The time available for tool calls ran out',
    tool_context_budget: 'The tool conversation reached its context size budget',
    tool_failed: 'The executor returned an error', result_returned: 'Result returned to the agent',
    chat_connection_closed: 'The chat connection closed before the answer',
    provider_tool_round_failed: 'The model did not complete a tool round',
    empty_response: 'The model finished without an answer',
    request_failed: 'Model request failed', incomplete: 'Response stream ended early',
    timeout: 'Execution timed out', canceled: 'Execution was canceled', interrupted: 'Execution was interrupted',
  };
}

export function AgentRunDetails({ projectID, runID, ru }: { projectID: number; runID: string; ru: boolean }) {
  const [open, setOpen] = useState(false);
  const [run, setRun] = useState<Run>();
  const [error, setError] = useState('');
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const load = async () => {
      try {
        const data = await apiRequest<Run>(
          `/api/pro/ai/projects/${projectID}/runs/${encodeURIComponent(runID)}`, String, { signal: controller.signal },
        );
        if (controller.signal.aborted) return;
        setRun(data);
        setError('');
        if (data.status === 'running') timer = setTimeout(load, 1500);
      } catch (cause) {
        if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : String(cause));
      }
    };
    void load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [open, projectID, runID]);

  const statuses = ru
    ? { running: 'В работе', partial: 'Выполнено частично', completed: 'Завершено', failed: 'Ошибка', canceled: 'Отменено' }
    : { running: 'Running', partial: 'Partially completed', completed: 'Completed', failed: 'Failed', canceled: 'Canceled' };
  const summaries = agentRunSummaries(ru);
  const duration = (ms: number) => ms < 1000 ? `${ms} ${ru ? 'мс' : 'ms'}`
    : `${(ms / 1000).toLocaleString(ru ? 'ru-RU' : 'en-US', { maximumFractionDigits: 1 })} ${ru ? 'с' : 's'}`;
  const kinds: Record<string, string> = { workflow: ru ? 'Сценарий' : 'Workflow', mcp: 'MCP', cli: 'CLI', lsp: 'LSP', files: ru ? 'Файлы' : 'Files', image: ru ? 'Изображение' : 'Image', delegation: ru ? 'Субагент' : 'Subagent', memory: ru ? 'Память' : 'Memory' };

  return <details className="mt-2 rounded-lg border border-border px-3 py-2 text-sm" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer font-medium">
      {ru ? 'Ход выполнения' : 'Execution details'}
      {run && <span className="ml-2 text-xs font-normal text-muted-foreground">{statuses[run.status]}</span>}
    </summary>
    <div className="mt-2 space-y-2">
      {error && <p role="alert" className="text-destructive">{error}</p>}
      {!run && !error && <p className="text-muted-foreground">{ru ? 'Загрузка…' : 'Loading…'}</p>}
      {run && <>
        <div className="text-muted-foreground">
          {run.agentName}{run.status !== 'running' && run.durationMs > 0 ? ` · ${duration(run.durationMs)}` : ''}
          {run.summary && <p>{summaries[run.summary] ?? run.summary}</p>}
        </div>
        {run.steps.length === 0 && run.status === 'completed' && <p className="text-muted-foreground">
          {ru ? 'Агент ответил без вызова инструментов.' : 'The agent answered without calling tools.'}
        </p>}
        {run.steps.length > 0 && <ol className="space-y-2">
          {run.steps.map((step, index) => <li key={index} className="rounded-md bg-muted/40 p-2">
            <div className="flex flex-wrap items-baseline justify-between gap-x-2">
              <span className="break-words font-medium">{kinds[step.kind] ? `${kinds[step.kind]} · ` : ''}
                {step.name === 'unassigned_tool' ? summaries.unassigned_tool : step.name}
              </span>
              <span className="text-xs text-muted-foreground">
                {statuses[step.status]}{step.status !== 'running' ? ` · ${duration(step.durationMs)}` : ''}
              </span>
            </div>
            {step.summary && <p className="text-muted-foreground">{summaries[step.summary] ?? step.summary}</p>}
            {step.exitCode !== undefined && <p>{ru ? 'Код выхода' : 'Exit code'} {step.exitCode}</p>}
            {step.resultItems !== undefined && <p>{ru ? 'Элементов в ответе' : 'Result items'} {step.resultItems}</p>}
            {step.run_id && <AgentRunDetails key={step.run_id} projectID={projectID} runID={step.run_id} ru={ru} />}
          </li>)}
        </ol>}
      </>}
      <code className="break-all text-xs text-muted-foreground">{runID}</code>
    </div>
  </details>;
}

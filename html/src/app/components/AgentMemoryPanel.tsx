import { useEffect, useRef, useState, type FormEvent } from 'react';
import { apiRequest } from '../utils/api';

type Draft = { topic: string; text: string };
type Memory = Draft & { id: string; status: 'saved' | 'pending' };
const empty: Draft = { topic: '', text: '' };
const button = 'rounded-lg border border-border px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'rounded-lg border border-border bg-background px-3 py-2 text-sm';

export function AgentMemoryPanel({ projectID, agentID, ru, suggestions, onSuggestions }: {
  projectID: number;
  agentID: string;
  ru: boolean;
  suggestions: boolean;
  onSuggestions: (enabled: boolean) => void;
}) {
  const base = `/api/pro/ai/projects/${projectID}/agents/${encodeURIComponent(agentID)}/memory`;
  const [rows, setRows] = useState<Memory[]>();
  const [draft, setDraft] = useState<Draft>(empty);
  const [editing, setEditing] = useState<Memory>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const form = useRef<HTMLFormElement>(null);
  const textTooLong = new TextEncoder().encode(draft.text.trim()).length > 1024;

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    void apiRequest<Memory[]>(base, String, { signal: controller.signal })
      .then(items => { if (!controller.signal.aborted) setRows(items); })
      .catch(cause => { if (!controller.signal.aborted) setError(cause.message); });
    return () => controller.abort();
  }, [base, refresh]);

  function clearDraft() {
    setEditing(undefined);
    setDraft(empty);
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError('');
    try {
      const saved = await apiRequest<Memory>(editing ? `${base}/${editing.id}` : base, String, {
        method: editing ? 'PUT' : 'POST', body: JSON.stringify(draft),
      });
      setRows(current => [saved, ...(current ?? []).filter(item => item.id !== saved.id && item.id !== editing?.id)]);
      clearDraft();
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function remove(item: Memory) {
    if (item.status === 'saved' && !window.confirm(ru ? `Удалить запись «${item.topic}»?` : `Delete “${item.topic}”?`)) return;
    setBusy(true);
    setError('');
    try {
      await apiRequest(`${base}/${item.id}`, String, { method: 'DELETE' });
      setRows(current => current?.filter(row => row.id !== item.id));
      if (editing?.id === item.id) clearDraft();
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <section className="space-y-5 rounded-2xl border border-border bg-card p-5">
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h3 className="font-semibold">{ru ? 'Память агента' : 'Agent memory'}</h3>
        <p className="mt-1 text-sm text-muted-foreground">{ru
          ? 'Сохранённые факты и предпочтения добавляются в контекст модели этого агента.'
          : 'Saved facts and preferences are included in this agent’s model context.'}</p>
      </div>
      <button type="button" className={button} disabled={busy} onClick={() => setRefresh(value => value + 1)}>
        {ru ? 'Обновить память' : 'Refresh memory'}
      </button>
    </div>
    <div className="space-y-2 rounded-xl bg-muted/50 p-3 text-sm">
      <label className="flex items-center gap-2 font-medium">
        <input type="checkbox" checked={suggestions} onChange={event => onSuggestions(event.target.checked)} />
        {ru ? 'Подтверждать автоматические записи' : 'Review automatic memories before saving'}
      </label>
      <p className="text-muted-foreground">{ru
        ? 'По умолчанию агент автоматически сохраняет полезные факты из всех каналов. Включите для проверки перед сохранением. Нужна модель с вызовом инструментов.'
        : 'By default, the agent automatically saves useful facts from every channel. Enable to review before saving. Requires a model with tool calling.'}</p>
      <p className="text-muted-foreground">{ru
        ? 'В чате можно написать «Запомни: Язык отчётов | Пиши отчёты на русском». Та же тема обновит запись.'
        : 'In chat, try “Remember: Report language | Write reports in English”. Reusing the topic updates the entry.'}</p>
    </div>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {(['pending', 'saved'] as const).map(status => {
      const items = rows?.filter(item => item.status === status);
      return <div key={status} className="space-y-2">
        <h4 className="font-medium">{status === 'pending'
          ? ru ? 'На рассмотрении' : 'Pending review'
          : ru ? 'Сохранённые записи' : 'Saved memories'}</h4>
        {items?.length === 0 && <p className="text-sm text-muted-foreground">{ru ? 'Записей пока нет.' : 'No entries yet.'}</p>}
        {items?.map(item => <article key={item.id} className="space-y-2 rounded-xl border border-border p-3">
          <h5 className="break-words text-sm font-semibold">{item.topic}</h5>
          <p className="whitespace-pre-wrap break-words text-sm">{item.text}</p>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={button} disabled={busy} onClick={() => {
              setEditing(item); setDraft({ topic: item.topic, text: item.text });
              form.current?.scrollIntoView({ block: 'nearest' });
            }}>{status === 'pending' ? ru ? 'Рассмотреть' : 'Review' : ru ? 'Изменить' : 'Edit'}</button>
            <button type="button" className={button} disabled={busy} onClick={() => void remove(item)}>
              {status === 'pending' ? ru ? 'Отклонить' : 'Reject' : ru ? 'Удалить' : 'Delete'}
            </button>
          </div>
        </article>)}
      </div>;
    })}
    <form ref={form} className="space-y-3 border-t border-border pt-4" onSubmit={save}>
      <h4 className="font-medium">{editing?.status === 'pending'
        ? ru ? 'Подтвердить предложение' : 'Approve suggestion'
        : editing ? ru ? 'Редактировать запись' : 'Edit memory' : ru ? 'Добавить запись' : 'Add memory'}</h4>
      <label className="grid gap-1 text-sm">{ru ? 'Тема' : 'Topic'}
        <input className={field} required maxLength={100} disabled={busy}
          value={draft.topic} onChange={event => setDraft({ ...draft, topic: event.target.value })} />
      </label>
      <label className="grid gap-1 text-sm">{ru ? 'Что запомнить' : 'What to remember'}
        <textarea className={field} rows={3} required maxLength={1024} disabled={busy}
          value={draft.text} onChange={event => setDraft({ ...draft, text: event.target.value })} />
      </label>
      {editing?.status === 'pending' && <p className="text-xs text-muted-foreground">{ru
        ? 'Подтверждение заменит сохранённую запись с такой же темой.'
        : 'Approval replaces a saved entry with the same topic.'}</p>}
      {textTooLong && <p role="alert" className="text-sm text-destructive">
        {ru ? 'Сократите текст записи до 1 КБ.' : 'Shorten the memory text to 1 KiB.'}
      </p>}
      <div className="flex gap-2">
        <button className={button} disabled={busy || textTooLong || !draft.topic.trim() || !draft.text.trim()}>
          {editing?.status === 'pending' ? ru ? 'Подтвердить' : 'Approve' : ru ? 'Сохранить запись' : 'Save memory'}
        </button>
        {editing && <button type="button" className={button} disabled={busy} onClick={clearDraft}>{ru ? 'Отмена' : 'Cancel'}</button>}
      </div>
    </form>
  </section>;
}

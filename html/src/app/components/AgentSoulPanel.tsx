import { useState } from 'react';

const maxBytes = 16 * 1024;
const button = 'rounded-xl border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';

export function AgentSoulPanel({ soul, ru, onSave }: {
  soul: string;
  ru: boolean;
  onSave: (soul: string) => void;
}) {
  const [draft, setDraft] = useState(soul);
  const [error, setError] = useState('');
  const [reading, setReading] = useState(false);
  const tooLong = new TextEncoder().encode(draft).length > maxBytes;
  const limit = ru ? 'SOUL.md должен занимать не больше 16 КБ.' : 'SOUL.md must be 16 KiB or less.';

  async function load(file: File) {
    setError('');
    if (file.size > maxBytes) {
      setError(limit);
      return;
    }
    setReading(true);
    try {
      setDraft(new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer()));
    } catch {
      setError(ru ? 'Не удалось прочитать файл Markdown в UTF-8.' : 'Could not read a UTF-8 Markdown file.');
    } finally {
      setReading(false);
    }
  }

  function download() {
    const url = URL.createObjectURL(new Blob([draft], { type: 'text/markdown;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'SOUL.md';
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  return <form className="space-y-4 rounded-2xl border border-border bg-card p-5" onSubmit={event => {
    event.preventDefault();
    if (!tooLong && !reading) onSave(draft);
  }}>
    <div>
      <h3 className="font-semibold">SOUL.md</h3>
      <p className="mt-1 text-sm text-muted-foreground">{ru
        ? 'Опишите характер, стиль общения и принципы этого агента. Сохранённый Markdown будет доступен в чате, REST и сценариях.'
        : 'Describe this agent’s personality, communication style, and principles. Saved Markdown is available in chat, REST, and workflows.'}</p>
    </div>
    <label className="grid gap-2 text-sm font-medium">
      {ru ? 'Душа агента' : 'Agent soul'}
      <textarea className="min-h-64 w-full resize-y rounded-xl border border-border bg-background px-3 py-2 font-mono text-sm"
        value={draft} onChange={event => { setDraft(event.target.value); setError(''); }} disabled={reading} />
    </label>
    {(error || tooLong) && <p role="alert" className="text-sm text-destructive">{error || limit}</p>}
    <div className="flex flex-wrap items-center gap-2">
      <button className={button} disabled={draft === soul || tooLong || reading}>{ru ? 'Сохранить' : 'Save'}</button>
      <label className={`${button} relative focus-within:ring-2 focus-within:ring-ring ${reading ? 'opacity-50' : 'cursor-pointer'}`}>
        {ru ? 'Загрузить Markdown' : 'Upload Markdown'}
        <input type="file" className="sr-only" accept=".md,.markdown,text/markdown" disabled={reading}
          onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) void load(file);
          }} />
      </label>
      <button type="button" className={button} disabled={reading || !draft} onClick={download}>
        {ru ? 'Скачать SOUL.md' : 'Download SOUL.md'}
      </button>
    </div>
  </form>;
}

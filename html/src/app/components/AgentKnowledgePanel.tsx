import { useEffect, useState, type FormEvent } from 'react';
import { dictionaries, type Language } from '../i18n';
import type { ProjectStatus, RAGCollection, RAGSearchResult } from '../types';
import { apiRequest } from '../utils/api';
import { ProjectKnowledgePanel } from './ProjectKnowledgePanel';

const collectionsPath = '/api/rag/collections';
const button = 'rounded-xl border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'w-full rounded-xl border border-border bg-background px-3 py-2 text-sm';
const emptyForm = { name: '', source_path: '', auto_reindex: false };

export function AgentKnowledgePanel({ project, language, collectionIDs, onChange }: {
  project: ProjectStatus;
  language: Language;
  collectionIDs: string[];
  onChange: (collectionIDs: string[]) => void;
}) {
  const ru = language === 'ru';
  const { labels, messages } = dictionaries[language];
  const [collections, setCollections] = useState<RAGCollection[]>([]);
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<RAGCollection>();
  const [form, setForm] = useState(emptyForm);
  const [busy, setBusy] = useState(false);
  const [indexing, setIndexing] = useState<string | null>(null);
  const [indexPaths, setIndexPaths] = useState<Record<string, string>>({});
  const [queries, setQueries] = useState<Record<string, string>>({});
  const [results, setResults] = useState<Record<string, RAGSearchResult[]>>({});
  const [error, setError] = useState('');

  function api<T>(path: string, init?: RequestInit) {
    return apiRequest<T>(path, status => `HTTP ${status}`, init);
  }

  useEffect(() => {
    const controller = new AbortController();
    void api<{ items: RAGCollection[] }>(collectionsPath, { signal: controller.signal })
      .then(({ items }) => setCollections(items))
      .catch(cause => { if (!controller.signal.aborted) setError(String(cause.message)); });
    return () => controller.abort();
  }, []);

  async function run(task: () => Promise<void>) {
    setBusy(true);
    setError('');
    try {
      await task();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
    }
  }

  function resetForm() {
    setForm(emptyForm);
    setEditing(undefined);
    setError('');
  }

  async function saveCollection(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    await run(async () => {
      const item = await api<RAGCollection>(editing ? `${collectionsPath}/${editing.collection_id}` : collectionsPath, {
        method: editing ? 'PUT' : 'POST',
        body: JSON.stringify({
          ...form,
          service_mode: editing?.service_mode ?? 'bleve_only',
          vector_connection_id: editing?.vector_connection_id ?? '',
        }),
      });
      setCollections(current => [...current.filter(existing => existing.collection_id !== item.collection_id), item]);
      setIndexPaths(current => ({ ...current, [item.collection_id]: item.source_path }));
      if (!editing) onChange([...collectionIDs, item.collection_id]);
      setOpen(false);
      resetForm();
    });
  }

  async function indexCollection(id: string) {
    const collection = collections.find(item => item.collection_id === id);
    if (!collection) return;
    setIndexing(id);
    await run(async () => {
      const path = (indexPaths[id] ?? collection.source_path ?? project.root_path).trim();
      await api(`${collectionsPath}/${id}/${path ? 'index' : 'reindex'}`, {
        method: 'POST', body: JSON.stringify(path ? { dir_path: path } : {}),
      });
      const { items } = await api<{ items: RAGCollection[] }>(collectionsPath);
      setCollections(items);
    });
    setIndexing(null);
  }

  async function uploadDocuments(id: string, files: File[]) {
    await run(async () => {
      for (const file of files) {
        const body = new FormData();
        body.append('file', file);
        body.append('storage_mode', 'keep');
        await api(`/api/pro/ragbox/collections/${id}/files:upload`, { method: 'POST', body });
      }
    });
  }

  async function searchCollection(event: FormEvent<HTMLFormElement>, id: string) {
    event.preventDefault();
    const query = queries[id]?.trim();
    if (!query) return;
    await run(async () => {
      const { items } = await api<{ items: RAGSearchResult[] }>(`${collectionsPath}/${id}/search`, {
        method: 'POST', body: JSON.stringify({ query, limit: 5 }),
      });
      setResults(current => ({ ...current, [id]: items }));
    });
  }

  function collectionActions(id: string) {
    const item = collections.find(collection => collection.collection_id === id);
    if (!item) return null;
    return <div className="mt-4 space-y-3">
      <div className="flex flex-wrap gap-2">
        <button className={button} disabled={busy} onClick={() => {
          setError('');
          setEditing(item);
          setForm({ name: item.name, source_path: item.source_path, auto_reindex: item.auto_reindex });
          setOpen(true);
        }}>{ru ? 'Настроить базу' : 'Configure knowledge base'}</button>
        <label className={`${button} cursor-pointer`}>
          {ru ? 'Загрузить документы' : 'Upload documents'}
          <input type="file" multiple className="hidden" disabled={busy} onChange={event => {
            const files = Array.from(event.target.files ?? []);
            event.target.value = '';
            if (files.length) void uploadDocuments(id, files);
          }} />
        </label>
      </div>
      <form className="flex gap-2" onSubmit={event => void searchCollection(event, id)}>
        <input className={field} aria-label={ru ? 'Поиск в базе знаний' : 'Search knowledge base'}
               value={queries[id] ?? ''} onChange={event => setQueries(current => ({ ...current, [id]: event.target.value }))} />
        <button className={button} disabled={busy || !queries[id]?.trim()}>{ru ? 'Найти' : 'Search'}</button>
      </form>
      {results[id]?.map(hit => <article key={hit.id} className="space-y-1 rounded-lg border border-border p-3 text-sm">
        <p className="break-all text-xs text-muted-foreground">{hit.file_path}</p>
        <p className="whitespace-pre-wrap">{hit.content}</p>
      </article>)}
      {results[id]?.length === 0 && <p className="text-sm text-muted-foreground">{ru ? 'Ничего не найдено' : 'No results found'}</p>}
    </div>;
  }

  const connected = collections.filter(item => collectionIDs.includes(item.collection_id));
  const available = collections.filter(item => item.service_mode !== 'ragbox_only' && !collectionIDs.includes(item.collection_id));

  return <div className="space-y-3">
    {!open && error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    <ProjectKnowledgePanel
      labels={labels}
      messages={{
        ...messages,
        connectedKnowledgeBasesDescription: ru ? 'Локальные базы знаний для поиска в контексте агента.' : 'Local knowledge bases searched for agent context.',
        connectKnowledgeBaseDescription: ru ? 'Выберите существующую коллекцию или создайте новую для агента.' : 'Choose an existing collection or create one for this agent.',
      }}
      connectRAGCollectionOpen={open}
      setConnectRAGCollectionOpen={setOpen}
      allRAGCollections={collections}
      availableRAGCollections={available}
      connectRAGCollectionToProject={id => { onChange([...collectionIDs, id]); setOpen(false); resetForm(); }}
      linkingCollectionId={null}
      selectedProject={{ ...project, rag_collections: connected }}
      disconnectRAGCollectionFromProject={id => onChange(collectionIDs.filter(item => item !== id))}
      busyProjectId={busy ? project.project_id : null}
      ragCollectionForm={form}
      setRAGCollectionForm={setForm}
      resetRAGCollectionForm={resetForm}
      createAndConnectRAGCollectionToProject={saveCollection}
      creatingRAGCollection={busy}
      ragIndexPaths={indexPaths}
      setRAGIndexPaths={setIndexPaths}
      indexRAGCollection={indexCollection}
      indexingCollectionId={indexing}
      agent={{ collectionActions, error, editTitle: editing ? ru ? 'Настройка базы знаний' : 'Knowledge base settings' : undefined }}
    />
  </div>;
}

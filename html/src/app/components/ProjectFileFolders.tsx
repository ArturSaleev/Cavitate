import {useEffect, useState, type FormEvent} from 'react';
import {agentProjectRequest} from '../hooks/useProjectWorkspace';

type FolderDraft = {alias: string; path: string; can_create: boolean; can_edit: boolean; lsp_enabled: boolean};
type Folder = FolderDraft & {id: string};

const emptyDraft: FolderDraft = {alias: '', path: '', can_create: false, can_edit: false, lsp_enabled: false};
const button = 'rounded-lg border border-border px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';
const field = 'block w-full rounded-lg border border-border bg-background px-3 py-2 text-sm';
const endpoint = '/file-folders';

export function ProjectFileFolders({projectID, ru, assignment, assignedFolderIDs}: {
    assignedFolderIDs: string[];
    projectID: number;
    ru: boolean;
    assignment: {agentName: string; ids: string[]; onChange: (ids: string[]) => void};
}) {
    const [folders, setFolders] = useState<Folder[]>();
    const [draft, setDraft] = useState<FolderDraft>(emptyDraft);
    const [adding, setAdding] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');

    useEffect(() => {
        const controller = new AbortController();
        void agentProjectRequest<Folder[]>(projectID, endpoint, {signal: controller.signal})
            .then(items => { if (!controller.signal.aborted) setFolders(items); })
            .catch(cause => { if (!controller.signal.aborted) setError(cause.message); });
        return () => controller.abort();
    }, [projectID]);

    async function add(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        setBusy(true);
        setError('');
        try {
            const existing = folders?.find(folder => folder.alias === draft.alias.trim() && folder.path === draft.path.trim()
                && !!folder.can_edit === draft.can_edit && folder.can_create === draft.can_create && !!folder.lsp_enabled === draft.lsp_enabled);
            const folder = existing ?? await agentProjectRequest<Folder>(projectID, endpoint, {method: 'POST', body: JSON.stringify(draft)});
            setFolders(current => [...(current ?? []).filter(item => item.id !== folder.id), folder].sort((a, b) => a.alias.localeCompare(b.alias)));
            assignment.onChange([...assignment.ids, folder.id]);
            setDraft(emptyDraft);
            setAdding(false);
        } catch (cause) {
            setError((cause as Error).message);
        } finally {
            setBusy(false);
        }
    }

    async function setPermission(folder: Folder, key: 'lsp_enabled' | 'can_edit', enabled: boolean) {
        setBusy(true);
        setError('');
        try {
            await agentProjectRequest(projectID, `${endpoint}/${folder.id}`, {
                method: 'PUT', body: JSON.stringify({[key]: enabled}),
            });
            setFolders(current => current?.map(item => item.id === folder.id ? {...item, [key]: enabled} : item));
        } catch (cause) {
            setError((cause as Error).message);
        } finally {
            setBusy(false);
        }
    }

    function remove(folder: Folder) {
        assignment.onChange(assignment.ids.filter(id => id !== folder.id));
    }

    const visibleFolders = folders?.filter(folder => assignment.ids.includes(folder.id));

    const unassignedFolders = folders?.filter(folder => !assignedFolderIDs.includes(folder.id)) ?? [];

    return <section className="space-y-4 rounded-2xl border border-border bg-card p-5">
        <h3 className="font-semibold">{ru ? `Папки агента «${assignment.agentName}»` : `Folders for “${assignment.agentName}”`}</h3>
        <p className="text-sm text-muted-foreground">{ru
            ? 'Добавленная папка сразу доступна этому агенту. Папки других агентов здесь не отображаются.'
            : 'Added folders are immediately available to this agent. Other agents’ folders are not shown here.'}</p>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        {visibleFolders?.length === 0 && <p className="text-sm text-muted-foreground">
            {ru ? 'У этого агента пока нет папок.' : 'This agent has no folders yet.'}
        </p>}
        {visibleFolders?.map(folder => {
            const mode = folder.can_edit ? (ru ? 'Чтение и редактирование' : 'Read and edit') : folder.can_create ? (ru ? 'Чтение и создание' : 'Read and create') : (ru ? 'Только чтение' : 'Read only');
            return <div key={folder.id} className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-3 text-sm">
                    <span className="font-medium">{folder.alias}</span>
                    <code className="break-all text-muted-foreground">{folder.path}</code>
                    <span>{mode}</span>
                    <label className="flex items-center gap-2">
                        <input type="checkbox" checked={!!folder.lsp_enabled} disabled={busy}
                            onChange={event => void setPermission(folder, 'lsp_enabled', event.target.checked)}/>
                        {ru ? 'Анализ кода (LSP)' : 'Code navigation (LSP)'}
                    </label>
                    <label className="flex items-center gap-2"><input type="checkbox" checked={!!folder.can_edit} disabled={busy} onChange={event => void setPermission(folder, 'can_edit', event.target.checked)}/>{ru ? 'Редактирование файлов' : 'Edit files'}</label>
                    <button className={`${button} ml-auto`} disabled={busy} onClick={() => remove(folder)}>
                        {ru ? 'Убрать у агента' : 'Remove from agent'}
                    </button>
                </div>;
        })}
        {unassignedFolders.length > 0 && <details className="rounded-lg border border-border p-3 text-sm">
            <summary className="cursor-pointer">{ru ? 'Ранее сохранённые папки без агента' : 'Saved folders without an agent'} · {unassignedFolders.length}</summary>
            <p className="mt-2 text-muted-foreground">{ru ? 'Эти записи сохранились в проекте. Можно восстановить доступ для текущего агента без повторного ввода пути.' : 'These project records are preserved. Restore access for the current agent without entering the path again.'}</p>
            {unassignedFolders.map(folder => <div key={folder.id} className="mt-3 flex flex-wrap items-center gap-2">
                <span>{folder.alias}</span><code className="break-all text-muted-foreground">{folder.path}</code>
                <button type="button" className={button} disabled={busy} onClick={() => assignment.onChange([...assignment.ids, folder.id])}>{ru ? 'Восстановить у этого агента' : 'Restore for this agent'}</button>
            </div>)}
        </details>}
        {!adding ? <button className={button} disabled={busy || !folders} onClick={() => setAdding(true)}>
                {ru ? '+ Добавить папку' : '+ Add folder'}
            </button> : <form className="space-y-3" onSubmit={add}>
                <label className="block space-y-1 text-sm">
                    <span>{ru ? 'Короткое имя' : 'Folder alias'}</span>
                    <input className={field} required pattern={String.raw`[a-z0-9][a-z0-9_\-]{0,59}`} placeholder="inbox" value={draft.alias}
                        onChange={event => setDraft({...draft, alias: event.target.value})}/>
                </label>
                <label className="block space-y-1 text-sm">
                    <span>{ru ? 'Абсолютный путь на сервере' : 'Absolute path on the host'}</span>
                    <input className={field} required maxLength={4096} placeholder="/srv/demo/inbox" value={draft.path}
                        onChange={event => setDraft({...draft, path: event.target.value})}/>
                </label>
                <label className="flex items-center gap-2 text-sm">
                    <input type="checkbox" checked={draft.can_create} onChange={event => setDraft({...draft, can_create: event.target.checked})}/>
                    {ru ? 'Разрешить создание новых файлов' : 'Allow creating new files'}
                </label>
                <label className="flex items-center gap-2 text-sm">
                    <input type="checkbox" checked={draft.lsp_enabled} onChange={event => setDraft({...draft, lsp_enabled: event.target.checked})}/>
                    {ru ? 'Анализ кода (LSP) для доверенной папки' : 'Code navigation (LSP) for a trusted folder'}
                </label>
                <div className="flex gap-2">
                    <button className={button} disabled={busy}>{ru ? 'Добавить' : 'Add'}</button>
                    <button type="button" className={button} disabled={busy} onClick={() => setAdding(false)}>{ru ? 'Отмена' : 'Cancel'}</button>
                </div>
            </form>}
    </section>;
}

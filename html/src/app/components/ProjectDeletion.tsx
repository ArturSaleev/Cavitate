import { useState } from 'react';
import type { ProjectStatus } from '../types';
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger,
} from './ui/alert-dialog';

const destructive = 'rounded-xl bg-destructive px-3 py-2 text-sm font-medium text-white hover:bg-destructive/90 disabled:opacity-50';

export function ProjectDeletion({ project, ru, onDelete }: {
  project: ProjectStatus;
  ru: boolean;
  onDelete: (projectID: number) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const label = ru ? 'Удалить проект' : 'Delete project';

  async function remove() {
    setBusy(true);
    setError('');
    try {
      await onDelete(project.project_id);
      setOpen(false);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
    }
  }

  return <section className="space-y-3 rounded-2xl border border-destructive/40 bg-card p-5">
    <h3 className="font-semibold">{ru ? 'Настройки проекта' : 'Project settings'}</h3>
    <p className="text-sm text-muted-foreground">{ru
      ? 'Удаление проекта удаляет его агентов, чаты, сценарии и историю запусков.'
      : 'Deleting the project removes its agents, chats, workflows and run history.'}</p>
    <AlertDialog open={open} onOpenChange={next => {
      if (busy) return;
      setError('');
      setOpen(next);
    }}>
      <AlertDialogTrigger className={destructive}>{label}</AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{ru ? `Удалить проект «${project.name}»?` : `Delete project “${project.name}”?`}</AlertDialogTitle>
          <AlertDialogDescription>{ru
            ? 'Проект, его агенты, чаты и сценарии будут удалены без возможности восстановления.'
            : 'The project, its agents, chats and workflows will be permanently deleted.'}</AlertDialogDescription>
        </AlertDialogHeader>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{ru ? 'Отмена' : 'Cancel'}</AlertDialogCancel>
          <button className={destructive} type="button" disabled={busy} onClick={() => void remove()}>
            {busy ? (ru ? 'Удаляем…' : 'Deleting…') : label}
          </button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </section>;
}

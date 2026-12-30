import {useRef, useState} from 'react';
import {Download, Loader2, Upload} from 'lucide-react';
import {TooltipIconButton} from './ui/tooltip-icon-button';
import {apiRequest, downloadAPIFile} from '../utils/api';

export function ProjectTransfer({projectID, projectName, ru, onImported, onStatus}: {
  projectID?: number; projectName?: string; ru: boolean; onImported: (id: number) => Promise<void>;
  onStatus: (message: string, error: boolean) => void;
}) {
  const archiveName = (projectName ?? '').replace(/[<>:"/\\|?*\u0000-\u001f\u007f]/g, '-').slice(0, 120).replace(/^[. ]+|[. ]+$/g, '') || 'project';
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  async function run(action: () => Promise<void>) {
    setBusy(true); onStatus('', false);
    try {await action();} catch (cause) {onStatus(cause instanceof Error ? cause.message : String(cause), true);}
    finally {setBusy(false);}
  }
  return <>
    <TooltipIconButton disabled={busy || !projectID} label={ru ? 'Экспортировать проект' : 'Export project'}
      onClick={() => void run(() => downloadAPIFile(`/api/pro/ai/projects/${projectID}/export`, `${archiveName}.zip`))}>
      <Download aria-hidden="true"/>
    </TooltipIconButton>
    <TooltipIconButton disabled={busy} aria-busy={busy} label={busy ? (ru ? 'Перенос проекта…' : 'Transferring project…') : (ru ? 'Импортировать проект' : 'Import project')}
      onClick={() => input.current?.click()}>
      {busy ? <Loader2 className="animate-spin" aria-hidden="true"/> : <Upload aria-hidden="true"/>}
    </TooltipIconButton>
    <input ref={input} type="file" accept=".zip,application/zip" className="hidden" onChange={event => {
      const file = event.target.files?.[0]; event.target.value = '';
      if (file) void run(async () => {
        if (file.size > 256 * 1024 * 1024) throw new Error(ru ? 'Архив больше 256 МиБ.' : 'Archive exceeds 256 MiB.');
        const saved = await apiRequest<{project_id: number}>('/api/pro/ai/projects/import', String,
          {method: 'POST', headers: {'Content-Type': 'application/zip'}, body: file});
        await onImported(saved.project_id);
        onStatus(ru ? 'Проект импортирован. Подключите OAuth заново и введите ключи авторизации.' : 'Project imported. Reconnect OAuth and enter authorization keys.', false);
      });
    }}/>
  </>;
}

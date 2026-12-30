import {useEffect, useState} from 'react';
import {apiRequest} from '../utils/api';

type FunnelStatus = {installed: boolean; ready: boolean; enabled: boolean; autoStart: boolean; active: boolean; url?: string; status: string};
const button = 'rounded-lg border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';

export function ProjectFunnelPanel({projectID, ru, onChanged}: {projectID: number; ru: boolean; onChanged: () => Promise<unknown>}) {
  const endpoint = `/api/pro/ai/projects/${projectID}/telegram-funnel`;
  const [status, setStatus] = useState<FunnelStatus>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const descriptions: Record<string, string> = ru ? {
    not_installed: 'Tailscale не найден. Это необязательная возможность: установите Tailscale, если хотите получать Telegram-сообщения без собственного публичного сервера.',
    not_running: 'Tailscale недоступен. Запустите приложение Tailscale и проверьте доступ Cavitate к его CLI.',
    login_required: 'Войдите в аккаунт Tailscale и подключите этот компьютер.',
    dns_required: 'В Tailscale ещё нет имени .ts.net для этого компьютера. Проверьте MagicDNS и HTTPS.',
    funnel_unavailable: 'Не удалось прочитать настройки Funnel. Проверьте версию Tailscale и права доступа.',
    ready: 'Tailscale готов. Можно включить публичный обработчик Telegram для этого проекта.',
    active: 'Funnel проекта активен. Публикуется только обработчик Telegram; админ-панель недоступна через этот маршрут.',
    inactive: 'Funnel сохранён, но сейчас не активен. Нажмите «Включить Funnel».',
    permission_required: 'Tailscale не включил Funnel. Возможно, требуется разрешить Funnel/HTTPS в аккаунте Tailscale или предоставить доступ к CLI. После этого повторите включение.',
    conflict: 'На HTTPS-порту 8443 обнаружена чужая конфигурация. Cavitate не будет её изменять или публиковать.',
    failed: 'Операция не завершена. Проверьте Tailscale и повторите проверку.',
    disabled: 'Funnel проекта отключён.',
    disabled_pending_cleanup: 'Приём сообщений отключён. Когда Tailscale станет доступен, Cavitate удалит оставшийся маршрут проекта.',
  } : {
    not_installed: 'Tailscale was not found. This feature is optional; install Tailscale to receive Telegram updates without your own public server.',
    not_running: 'Tailscale is unavailable. Start it and check that Cavitate can access its CLI.',
    login_required: 'Sign in to Tailscale and connect this computer.',
    dns_required: 'This computer has no .ts.net name yet. Check MagicDNS and HTTPS.',
    funnel_unavailable: 'Cannot read Funnel settings. Check the Tailscale version and permissions.',
    ready: 'Tailscale is ready. You can enable the public Telegram receiver for this project.',
    active: 'Project Funnel is active. Only the Telegram receiver is published; this route does not expose the admin UI.',
    inactive: 'Funnel is saved but inactive. Click Enable Funnel.',
    permission_required: 'Tailscale did not enable Funnel. You may need to allow Funnel/HTTPS in Tailscale or grant CLI access, then retry.',
    conflict: 'HTTPS port 8443 has a foreign configuration. Cavitate will not modify or publish it.',
    failed: 'The operation did not complete. Check Tailscale and retry.',
    disabled: 'Project Funnel is disabled.',
    disabled_pending_cleanup: 'Incoming requests are disabled. Cavitate will remove the remaining project route when Tailscale becomes available.',
  };
  useEffect(() => {
    const controller = new AbortController();
    void apiRequest<FunnelStatus>(endpoint, String, {signal: controller.signal}).then(setStatus)
      .catch(cause => {if (!controller.signal.aborted) setError(cause.message);});
    return () => controller.abort();
  }, [endpoint]);
  async function check() {
    setBusy(true); setError('');
    try {setStatus(await apiRequest<FunnelStatus>(endpoint, String));} catch (cause) {setError(String(cause));}
    finally {setBusy(false);}
  }
  async function change(enabled: boolean, autoStart = status?.autoStart ?? true) {
    setBusy(true); setError('');
    try {
      const result = await apiRequest<FunnelStatus>(endpoint, String, {method: 'PUT', body: JSON.stringify({enabled, autoStart})});
      setStatus(result); await onChanged();
    } catch (cause) {setError(String(cause));} finally {setBusy(false);}
  }
  return <section className="space-y-3 rounded-xl border border-border bg-card p-4">
    <h3 className="font-semibold">Telegram · Tailscale Funnel</h3>
    <p className="text-sm text-muted-foreground">{ru ? 'Настройка относится ко всему текущему проекту. Собственный публичный HTTPS-адрес вместо Funnel тоже поддерживается.' : 'This setting belongs to the current project. Your own public HTTPS address can also be used instead of Funnel.'}</p>
    <p role="status" className="text-sm">{busy ? (ru ? 'Проверка и настройка…' : 'Checking and configuring…') : status ? (descriptions[status.status] ?? status.status) : (ru ? 'Проверка Tailscale…' : 'Checking Tailscale…')}</p>
    {status?.url && <code className="block break-all text-xs text-muted-foreground">{status.url}</code>}
    <label className="flex items-center gap-2 text-sm">
      <input type="checkbox" checked={status?.autoStart ?? true} disabled={busy || !status}
        onChange={event => {const autoStart = event.target.checked; if (status?.enabled) void change(true, autoStart); else setStatus(current => current && {...current, autoStart});}}/>
      {ru ? 'Восстанавливать при запуске Cavitate' : 'Restore when Cavitate starts'}
    </label>
    <div className="flex flex-wrap gap-2">
      <button type="button" className={button} disabled={busy} onClick={() => void check()}>{ru ? 'Проверить Tailscale' : 'Check Tailscale'}</button>
      <button type="button" className={button} disabled={busy || !status?.ready || status.active} onClick={() => void change(true)}>{ru ? 'Включить Funnel' : 'Enable Funnel'}</button>
      {status?.enabled && <button type="button" className={button} disabled={busy} onClick={() => void change(false)}>{ru ? 'Отключить Funnel' : 'Disable Funnel'}</button>}
    </div>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
  </section>;
}

import {useEffect, useState} from 'react';
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger} from './ui/dialog';
import {apiRequest} from '../utils/api';

type Member = {session: string; id?: string; name?: string; owner?: boolean};
type Response = {access: {members: Member[]; expires: number; attempts: number; revision?: number}; code: string};
const button = 'rounded-lg border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50';

export function TelegramAccess({base, connectionID, ru}: {base:string; connectionID:string; ru:boolean}) {
  const [open,setOpen] = useState(false);
  const [data,setData] = useState<Response>();
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState('');
  const [now,setNow] = useState(Date.now());
  const url = base + '/plugins/' + encodeURIComponent(connectionID) + '/telegram-access';
  const t = (r:string,e:string) => ru ? r : e;
  const seconds = Math.max(0,(data?.access.expires || 0) - Math.floor(now/1000));
  async function update(action?:string,session?:string) {
    setBusy(true);setError('');
    try {
      const result = await apiRequest<Response>(url,String,action ? {method:'POST',body:JSON.stringify({action,session})} : {});
      setNow(Date.now());
      setData(old => !action && old && old.access.expires===result.access.expires ? {...result,code:old.code} : result);
    } catch {setError(t('Не удалось обновить доступ. Повторите запрос.','Could not update access. Please retry.'));}
    finally {setBusy(false);}
  }
  useEffect(()=>{
    if(!open){setData(undefined);return;}
    void update();
  },[open,url]);
  useEffect(()=>{
    if(!open || !data?.access.expires)return;
    const clock=window.setInterval(()=>setNow(Date.now()),1000);
    const poll=window.setInterval(()=>{if(!busy)void update();},5000);
    return ()=>{clearInterval(clock);clearInterval(poll);};
  },[open,data?.access.expires,busy]);
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild><button className={button} type="button">{t('Управление доступом','Manage access')}</button></DialogTrigger>
    <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{t('Доступ к Telegram-боту','Telegram bot access')}</DialogTitle>
        <DialogDescription>{t('Только личные чаты. Бот игнорирует сообщения из групп и от пользователей без доступа.','Private chats only. The bot ignores groups and unpaired users.')}</DialogDescription>
      </DialogHeader>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {data && <>
        <div className="divide-y rounded-xl border px-3">
          {!data.access.members?.length && <p className="py-3 text-sm text-muted-foreground">{t('Пока никто не подключён.','No one connected yet.')}</p>}
          {data.access.members?.map(m=><div key={m.session} className="flex items-center justify-between gap-3 py-3 text-sm">
            <div className="min-w-0 break-all"><strong>{m.name || (m.owner ? t('Владелец','Owner') : 'Telegram')}</strong>
              <div className="text-xs text-muted-foreground">{m.owner && m.name && t('Владелец · ','Owner · ')}{m.id ? 'ID '+m.id : t('Ранее подключённый чат','Previously linked chat')}</div></div>
            <button className={button} type="button" disabled={busy} onClick={()=>{if(window.confirm(t('Отозвать доступ? Для повторного входа нужен новый код.','Revoke access? A new code will be required.')))void update('revoke',m.session);}}>{t('Отозвать','Revoke')}</button>
          </div>)}
        </div>
        {seconds>0 && <div className="space-y-2 rounded-xl bg-muted p-4 text-sm">
          {data.code && <><p>{t('Отправьте эту команду боту в личном чате.','Send this command to the bot in a private chat.')}</p>
            <code className="block select-all text-lg font-semibold tracking-wide">/auth {data.code}</code></>}
          <p>{t('Осталось','Remaining')} {Math.floor(seconds/60)}:{String(seconds%60).padStart(2,'0')} · {t('Попыток','Attempts')} {data.access.attempts}</p>
          <button type="button" className={button} disabled={busy} onClick={()=>void update('cancel')}>{t('Отменить код','Cancel code')}</button>
        </div>}
        <p className="text-xs text-muted-foreground">{t('Код действует 5 минут для одного пользователя. Новый код отменяет предыдущий. Пользователь получит доступ к агенту и его инструментам.','Each code is valid for one user for 5 minutes. A new code replaces the previous one. Users gain access to the agent and its tools.')}</p>
      </>}
      <div className="flex flex-wrap gap-2">
        <button type="button" className="rounded-lg bg-primary px-3 py-2 text-sm text-primary-foreground disabled:opacity-50" disabled={busy||!data} onClick={()=>void update('issue')}>{seconds>0?t('Новый код','New code'):t('Добавить пользователя','Add user')}</button>
        <button type="button" className={button} disabled={busy} onClick={()=>void update()}>{t('Обновить','Refresh')}</button>
      </div>
    </DialogContent>
  </Dialog>
}

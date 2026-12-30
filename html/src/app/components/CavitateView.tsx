import {AgentGeneratedImage} from './AgentGeneratedImage';
import {AgentTasksPanel} from './AgentTasksPanel';
import { createPortal } from 'react-dom';
import { useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent, type ReactNode } from 'react';
import {
  ActionBarPrimitive, AssistantRuntimeProvider, AttachmentPrimitive, BranchPickerPrimitive, CompositeAttachmentAdapter, SimpleImageAttachmentAdapter, SimpleTextAttachmentAdapter, ComposerPrimitive, MessagePrimitive, ThreadPrimitive,
  useAuiState, useLocalRuntime, type ChatModelAdapter, type ExportedMessageRepository,
} from '@assistant-ui/react';
import { MarkdownTextPrimitive, type CodeHeaderProps } from '@assistant-ui/react-markdown';
import remarkGfm from 'remark-gfm';
import { ArrowDown, ArrowUp, Asterisk, Check, ChevronDown, ChevronLeft, ChevronRight, CodeXml, Copy as CopyIcon, ExternalLink, KeyRound, Link2, MessageSquare, Orbit, Paperclip, Plus, RefreshCw, RotateCcw, Sparkles, Square, Terminal, Trash2, X } from 'lucide-react';
import { EventSourceParserStream } from 'eventsource-parser/stream';
import { apiRequest, fetchAPI } from '../utils/api';
import type { Language } from '../i18n';
import type { ProjectStatus } from '../types';
import { useProjectWorkspace } from '../hooks/useProjectWorkspace';
import { AgentRunDetails } from './AgentRunDetails';
import { AgentEditorDialog } from './AgentEditorDialog';
import { AgentProjectPanel } from './AgentProjectPanel';
import { AgentChatTree, createAgentChat, emptyAgentSettings, loadChatWorkspace, newChatId, readChatStorage, type AgentChat, type AgentSettings, type ChatWorkspace } from './AgentChatTree';

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from './ui/dropdown-menu';

import { Tabs, TabsContent, TabsList, TabsTrigger } from './ui/tabs';

const documentTypes = '.pdf,.docx,.xlsx,.pptx';
const isDocument = (file: File) => /\.(pdf|docx|xlsx|pptx)$/i.test(file.name);
const imageTypes = ['image/png', 'image/jpeg', 'image/webp'];
const attachmentAdapter = new CompositeAttachmentAdapter([
  Object.assign(new SimpleImageAttachmentAdapter(), { accept: imageTypes.join(',') }),
  Object.assign(new SimpleTextAttachmentAdapter(), { accept: 'text/*,application/json,application/xml,.txt,.md,.csv,.json,.xml,.log,.yaml,.yml' }),
]);

const base = '/api/pro/ai';
const field = 'w-full rounded-xl border border-border bg-background px-3 py-2 text-sm';
const button = 'rounded-xl border border-border bg-card px-4 py-2 text-sm hover:bg-accent disabled:opacity-50';
const primary = 'rounded-xl bg-brand-solid px-4 py-2 text-sm text-white disabled:opacity-50';

type Connection = { id: number; name: string; base_url?: string; provider?: string };
type Connections = { connections: Connection[] };
type OAuthFlow = { url: string; state: string; user_code?: string; provider: string; chatId: string };
const oauthProviders = [
  { id: 'codex', name: 'OpenAI Codex', icon: Terminal, tone: 'bg-indigo-500/10 text-indigo-500 dark:text-indigo-300' },
  { id: 'claude', name: 'Claude', icon: Asterisk, tone: 'bg-orange-500/10 text-orange-600 dark:text-orange-300' },
  { id: 'antigravity', name: 'Antigravity', icon: Sparkles, tone: 'bg-sky-500/10 text-sky-600 dark:text-sky-300' },
  { id: 'qwen', name: 'Qwen', icon: Sparkles, tone: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-300' },
  { id: 'kimi', name: 'Kimi', icon: CodeXml, tone: 'bg-violet-500/10 text-violet-600 dark:text-violet-300' },
  { id: 'xai', name: 'xAI (Grok)', icon: Orbit, tone: 'bg-zinc-500/10 text-zinc-700 dark:text-zinc-200' },
];
type Copy = ReturnType<typeof labels>;

function labels(language: Language) {
  return language === 'ru' ? {
    connections: 'Подключения', newConnection: 'Добавить API-подключение', name: 'Название',
    url: 'Базовый URL API', key: 'API-ключ (если требуется)', save: 'Сохранить', remove: 'Удалить',
    oauth: 'Вход через OAuth', provider: 'Провайдер', deviceCode: 'Код для входа', cancel: 'Закрыть', connect: 'Начать вход', open: 'Открыть страницу входа',
    callback: 'URL после перенаправления', finish: 'Передать URL', waiting: 'Ожидаем завершения входа…',
    connected: 'Авторизация завершена.', oauthError: 'Вход не завершился. Начните новый вход.',
    callbackHelp: 'Если обратный вызов не дошёл до Cavitate, вставьте полный URL из адресной строки после перенаправления.',
    setup: 'Настроить подключения', chooseConnection: 'Выберите подключение', chooseModel: 'Выберите модель',
    emptyModels: 'Подключение пока не вернуло моделей.', select: 'Выберите модель, чтобы начать чат.',
    attach: 'Прикрепить файлы и картинки', removeAttachment: 'Убрать вложение', fileLimit: 'До 8 вложений. PNG, JPEG и WebP до 1 МБ, текстовые файлы до 128 КБ, PDF и Office до 4 МБ.',
    greeting: 'Чем могу помочь?', greetingHint: 'Начните диалог с выбранной моделью.', input: 'Напишите сообщение…', send: 'Отправить', stop: 'Остановить',
    you: 'Вы', assistant: 'Ассистент', copy: 'Копировать', copyCode: 'Копировать код', copied: 'Скопировано', retry: 'Повторить ответ', bottom: 'К последнему сообщению', previous: 'Предыдущий ответ', next: 'Следующий ответ', interrupted: 'Поток ответа прервался.',
    reload: 'Обновить модели', newChat: 'Новый чат', agents: 'Агенты и чаты', storageError: 'Не удалось сохранить историю в этом браузере.',
  } : {
    connections: 'Connections', newConnection: 'Add an API connection', name: 'Name',
    url: 'API base URL', key: 'API key (if required)', save: 'Save', remove: 'Remove',
    oauth: 'Sign in with OAuth', provider: 'Provider', deviceCode: 'Sign-in code', cancel: 'Close', connect: 'Start sign-in', open: 'Open sign-in page',
    callback: 'URL after redirect', finish: 'Submit callback URL', waiting: 'Waiting for sign-in…',
    connected: 'Sign-in complete.', oauthError: 'Sign-in did not complete. Start a new sign-in.',
    callbackHelp: 'If the sign-in callback cannot reach Cavitate, paste the full redirected URL from the address bar.',
    setup: 'Manage connections', chooseConnection: 'Select a connection', chooseModel: 'Select a model',
    emptyModels: 'This connection returned no models.', select: 'Select a model to start chatting.',
    attach: 'Attach files and images', removeAttachment: 'Remove attachment', fileLimit: 'Up to 8 attachments. PNG, JPEG and WebP up to 1 MiB, text files up to 128 KiB, PDF and Office up to 4 MiB.',
    greeting: 'How can I help?', greetingHint: 'Start a conversation with the selected model.', input: 'Send a message…', send: 'Send', stop: 'Stop',
    you: 'You', assistant: 'Assistant', copy: 'Copy', copyCode: 'Copy code', copied: 'Copied', retry: 'Regenerate response', bottom: 'Scroll to latest message', previous: 'Previous response', next: 'Next response', interrupted: 'The response stream ended unexpectedly.',
    reload: 'Refresh models', newChat: 'New chat', agents: 'Agents and chats', storageError: 'Could not save chat history in this browser.',
  };
}

function request<T>(path: string, init?: RequestInit) {
  return apiRequest<T>(base + path, (status) => `HTTP ${status}`, init);
}

function post<T>(path: string, body: object) {
  return request<T>(path, { method: 'POST', body: JSON.stringify(body) });
}

const iconButton = 'inline-flex size-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-40';

function CodeHeader({ code, language, copy }: CodeHeaderProps & { copy: Copy }) {
  const [copiedCode, setCopiedCode] = useState<string>();
  const copied = code === copiedCode;
  return (
    <div className="mt-4 flex items-center justify-between rounded-t-xl border border-b-0 border-border bg-muted px-3 py-1 text-xs text-muted-foreground">
      <span>{language || 'code'}</span>
      <button type="button" className={iconButton} aria-label={copied ? copy.copied : copy.copyCode} title={copied ? copy.copied : copy.copyCode} onClick={() => {
        void navigator.clipboard?.writeText(code).then(() => setCopiedCode(code)).catch(() => {});
      }}>
        {copied ? <Check size={15} /> : <CopyIcon size={15} />}
      </button>
    </div>
  );
}

function ChatMarkdown({ copy, ru }: { copy: Copy; ru: boolean }) {
  const components = useMemo(() => ({
    CodeHeader: (props: CodeHeaderProps) => <CodeHeader {...props} copy={copy} />,
    a: ({ href, children }: { href?: string; children?: ReactNode }) => (
      <a href={href} target="_blank" rel="noreferrer" className="underline underline-offset-4">{children}</a>
    ),
    img: ({ src, alt }: { src?: string; alt?: string }) => <AgentGeneratedImage src={src} alt={alt} ru={ru}/>,
    table: ({ children }: { children?: ReactNode }) => (
      <div className="my-4 overflow-x-auto"><table className="w-full border-collapse text-sm">{children}</table></div>
    ),
  }), [copy, ru]);
  return (
    <MarkdownTextPrimitive
      smooth={false}
      remarkPlugins={[remarkGfm]}
      components={components}
      className="min-w-0 wrap-anywhere leading-relaxed
        [&_p]:my-3 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0
        [&_h1]:mt-5 [&_h1]:text-xl [&_h1]:font-semibold [&_h2]:mt-4 [&_h2]:text-lg [&_h2]:font-semibold
        [&_h3]:mt-4 [&_h3]:font-semibold [&_ul]:my-3 [&_ul]:list-disc [&_ul]:ps-6
        [&_ol]:my-3 [&_ol]:list-decimal [&_ol]:ps-6 [&_blockquote]:border-s-2 [&_blockquote]:border-border [&_blockquote]:ps-4
        [&_pre]:mb-4 [&_pre]:overflow-x-auto [&_pre]:rounded-b-xl [&_pre]:border [&_pre]:border-border [&_pre]:bg-muted/50 [&_pre]:p-4 [&_pre]:text-sm
        [&_:not(pre)>code]:rounded [&_:not(pre)>code]:bg-muted [&_:not(pre)>code]:px-1
        [&_th]:border [&_th]:border-border [&_th]:bg-muted [&_th]:p-2 [&_td]:border [&_td]:border-border [&_td]:p-2"
    />
  );
}

function ChatMessage({ copy, user, canRetry, projectID, language }: {
  copy: Copy; user?: boolean; canRetry?: boolean; projectID?: number; language?: Language;
}) {
  const messageStatus = useAuiState(state => state.message.status);
  const runID = useAuiState(state => state.message.metadata.custom.agentRunID);
  const restRole = useAuiState(state => state.message.metadata.custom.restRole);
  const restModel = useAuiState(state => state.message.metadata.custom.restModel);
  const restError = useAuiState(state => state.message.metadata.custom.restError);
  const restFinishReason = useAuiState(state => state.message.metadata.custom.restFinishReason);
  const parts = useMemo(() => ({ Text: () => <ChatMarkdown copy={copy} ru={language === 'ru'} /> }), [copy, language]);
  return (
    <MessagePrimitive.Root className={user ? 'flex min-w-0 flex-col items-end' : 'min-w-0'}>
      <span className="sr-only">{user ? copy.you : copy.assistant}</span>
      {user && <div className="mb-1 flex max-w-full flex-wrap justify-end gap-1 empty:hidden">
        <MessagePrimitive.Attachments>{({ attachment }) => (
          <span className="inline-flex max-w-full items-center gap-1 rounded-lg border border-border px-2 py-1 text-xs" title={attachment.name}>
            <Paperclip size={13} className="shrink-0" /><span className="truncate">{attachment.name}</span>
          </span>
        )}</MessagePrimitive.Attachments>
      </div>}
      {!user && messageStatus?.type === 'running' && <p role="status" className="mb-2 text-sm text-muted-foreground">{language === 'ru' ? 'Агент работает: ожидается ответ модели или результат инструментов. Для продолжения после закрытия чата используйте фоновое поручение.' : 'Agent is working: waiting for the model or tools. Use a background task to continue after closing the chat.'}</p>}
      {!user && messageStatus?.type === 'incomplete' && messageStatus.reason === 'cancelled' && <p role="status" className="mb-2 text-sm text-warning">{language === 'ru' ? 'Запрос отменён до завершения. Обычный запрос зависит от соединения с чатом; результат можно проверить в ходе выполнения. Для независимой работы используйте фоновое поручение.' : 'Request canceled before completion. Regular requests depend on the chat connection; check execution details. Use a background task for independent work.'}</p>}
      {typeof restRole === 'string' && <div className="mb-2 text-xs text-muted-foreground">
        {restRole === 'response'
          ? (language === 'ru' ? 'Ответ REST' : 'REST response')
          : (language === 'ru' ? 'Входящее сообщение REST' : 'REST input message')}
        {' · '}{typeof restModel === 'string' ? restModel : restRole}
        {typeof restFinishReason === 'string' && ` · ${restFinishReason}`}
      </div>}
      {typeof restError === 'string' && <p role="alert" className="mb-2 whitespace-pre-wrap break-words text-sm text-destructive">{restError}</p>}
      {user || typeof restRole === 'string'
        ? <div className="max-w-[90%] rounded-2xl bg-muted px-4 py-2.5 whitespace-pre-wrap wrap-anywhere"><MessagePrimitive.Parts /></div>
        : <MessagePrimitive.Parts components={parts} />}
      {!user && projectID && typeof runID === 'string' &&
        <AgentRunDetails key={runID} projectID={projectID} runID={runID} ru={language === 'ru'} />}
      <ActionBarPrimitive.Root className="mt-1 flex gap-0.5" hideWhenRunning>
        <ActionBarPrimitive.Copy className={iconButton} aria-label={copy.copy} title={copy.copy}>
          <CopyIcon size={15} />
        </ActionBarPrimitive.Copy>
        {!user && <>
          <ActionBarPrimitive.Reload disabled={!canRetry} className={iconButton} aria-label={copy.retry} title={copy.retry}>
            <RotateCcw size={15} />
          </ActionBarPrimitive.Reload>
          <BranchPickerPrimitive.Root hideWhenSingleBranch className="flex items-center text-xs tabular-nums text-muted-foreground">
            <BranchPickerPrimitive.Previous className={iconButton} aria-label={copy.previous} title={copy.previous}><ChevronLeft size={15} /></BranchPickerPrimitive.Previous>
            <BranchPickerPrimitive.Number /> / <BranchPickerPrimitive.Count />
            <BranchPickerPrimitive.Next className={iconButton} aria-label={copy.next} title={copy.next}><ChevronRight size={15} /></BranchPickerPrimitive.Next>
          </BranchPickerPrimitive.Root>
        </>}
      </ActionBarPrimitive.Root>
    </MessagePrimitive.Root>
  );
}

function Chat({ copy, language, connection, model, loadHistory, saveHistory, unavailable, controls, projectID, agentID, chatID, beforeSend, workflowMode }: {
  copy: Copy;
  language: Language;
  connection: string;
  model: string;
  loadHistory: () => ExportedMessageRepository | undefined;
  saveHistory: (history: ExportedMessageRepository) => void;
  unavailable: string;
  controls: ReactNode;
  projectID?: number;
  agentID?: string;
  chatID?: string;
  beforeSend: () => Promise<void>;
  workflowMode?: boolean;
}) {
  const fileInput = useRef<HTMLInputElement>(null);
  const [attaching, setAttaching] = useState(false);
  const [error, setError] = useState('');
  const adapter: ChatModelAdapter = {
    async *run({ messages, abortSignal }) {
      setError('');
      try {
        if (!workflowMode && (!connection || !model)) throw new Error(unavailable);
        await beforeSend();
        const endpoint = workflowMode
          ? `${base}/projects/${projectID}/agents/${encodeURIComponent(agentID!)}/chats/${encodeURIComponent(chatID!)}/completions`
          : `${base}/connections/${connection}/chat`;
        const response = await fetchAPI(endpoint, {
          method: 'POST',
          signal: abortSignal,
          body: JSON.stringify({
            model, project_id: projectID, agent_id: agentID, chat_id: chatID,
            messages: messages.map((message) => {
              const attachments = message.role === 'user' ? message.attachments.flatMap((attachment) => attachment.content ?? []) : [];
              const text = message.content.flatMap((part) => part.type === 'text' ? [part.text] : []);
              const attachedText = attachments.flatMap((part) => part.type === 'text' && !text.includes(part.text) ? [part.text] : []);
              const images = [...new Set([...message.content, ...attachments].flatMap((part) => part.type === 'image' ? [part.image] : []))];
              return { role: message.role, content: [...text, ...attachedText].join('\n'), ...(images.length ? { images } : {}) };
            }),
          }),
        });
        const runID = response.headers.get('X-Cavitate-Run-ID');
        if (runID) yield { metadata: { custom: { agentRunID: runID } } };
        if (!response.ok || !response.body) {
          const data = await response.json().catch(() => null);
          throw new Error(data?.error || `HTTP ${response.status}`);
        }
        const reader = response.body.pipeThrough(new TextDecoderStream())
          .pipeThrough(new EventSourceParserStream()).getReader();
        let answer = '';
        try {
          while (true) {
            const { value, done } = await reader.read();
            if (done) throw new Error(copy.interrupted);
            if (value.data === '[DONE]') break;
            const event = JSON.parse(value.data);
            if (event.error) {
              const message = typeof event.error === 'string' ? event.error : event.error.message;
              throw new Error(typeof message === 'string' && message ? message : copy.interrupted);
            }
            const delta = event.choices?.[0]?.delta?.content;
            if (typeof delta === 'string' && delta) {
              answer += delta;
              yield {
                content: [{ type: 'text', text: answer }],
                ...(runID ? { metadata: { custom: { agentRunID: runID } } } : {}),
              };
            }
          }
          if (!answer) throw new Error(copy.interrupted);
        } finally {
          await reader.cancel().catch(() => {});
          reader.releaseLock();
        }
      } catch (cause) {
        if (!abortSignal.aborted) {
          setError(cause instanceof Error ? cause.message : copy.interrupted);
          throw cause;
        }
      }
    },
  };
  const runtime = useLocalRuntime(adapter, { adapters: { attachments: attachmentAdapter } });

  async function attachFiles(files: File[]) {
    if (!files.length) return;
    setError('');
    const composer = runtime.thread.composer;
    if (composer.getState().attachments.length + files.length > 8 || files.some((file) =>
      file.size > (isDocument(file) ? 4 << 20 : imageTypes.includes(file.type) ? 1 << 20 : 128 << 10))) {
      setError(copy.fileLimit);
      return;
    }
    setAttaching(true);
    try {
      for (const file of files) {
        if (!isDocument(file)) {
          await composer.addAttachment(file);
          continue;
        }
        const extracted = await request<{ text: string }>(`/attachments/extract?name=${encodeURIComponent(file.name)}`, {
          method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file,
        });
        await composer.addAttachment(new File([extracted.text], file.name, { type: 'text/plain' }));
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : copy.fileLimit);
    } finally {
      setAttaching(false);
    }
  }
  useEffect(() => {
    const thread = runtime.thread;
    const history = loadHistory();
    if (history && Array.isArray(history.messages)) {
      try {
        thread.import({
          ...history,
          messages: history.messages.map(({ message, ...item }) => ({
            ...item,
            message: {
              ...message,
              createdAt: new Date(message.createdAt),
              ...(message.status?.type === 'running' ? { status: { type: 'incomplete', reason: 'cancelled' } as const } : {}),
            },
          })),
        });
      } catch {
        thread.import({ messages: [] });
      }
    }
    let persisted = JSON.stringify(thread.export());
    let timer: ReturnType<typeof setTimeout> | undefined;
    const persist = () => {
      clearTimeout(timer);
      const snapshot = thread.export();
      const encoded = JSON.stringify(snapshot);
      if (!snapshot.messages.length || encoded === persisted) return;
      persisted = encoded;
      saveHistory(snapshot);
    };
    const unsubscribe = thread.subscribe(() => {
      if (!thread.getState().isRunning) {
        persist();
      } else if (!timer) {
        // Save the user message and partial output without a write per chunk.
        timer = setTimeout(() => {
          timer = undefined;
          persist();
        }, 350);
      }
    });
    window.addEventListener('pagehide', persist);
    return () => {
      window.removeEventListener('pagehide', persist);
      unsubscribe();
      if (thread.getState().isRunning) thread.cancelRun();
      persist();
    };
  }, [runtime, loadHistory, saveHistory]);
  const messageComponents = useMemo(() => ({
    UserMessage: () => <ChatMessage copy={copy} user />,
    AssistantMessage: () => <ChatMessage copy={copy} canRetry={!unavailable} projectID={projectID} language={language} />,
  }), [copy, unavailable, projectID, language]);
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ThreadPrimitive.Root className="flex min-h-0 flex-1 flex-col">
        <ThreadPrimitive.Viewport className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain">
          {projectID && agentID && <div className="mx-auto w-full max-w-4xl px-4 pt-3"><AgentTasksPanel projectID={projectID} agentID={agentID} chatID={chatID} ru={language === 'ru'}/></div>}
          <ThreadPrimitive.Empty>
            <div className="mx-auto flex flex-1 flex-col items-center justify-center px-4 py-8 text-center">
              <MessageSquare className="mb-4 size-8 text-muted-foreground" aria-hidden />
              <p className="text-2xl font-semibold tracking-tight sm:text-3xl">{copy.greeting}</p>
              <p className="mt-2 text-sm text-muted-foreground">{unavailable || copy.greetingHint}</p>
            </div>
          </ThreadPrimitive.Empty>
          <div className="mx-auto flex w-full max-w-3xl flex-col gap-6 px-4 py-6 sm:px-6">
            <ThreadPrimitive.Messages components={messageComponents} />
          </div>
          <ThreadPrimitive.ViewportFooter className="sticky bottom-0 z-10 mt-auto w-full shrink-0 bg-background px-4 pb-4 sm:px-6">
            <div className="relative mx-auto max-w-[45rem]">
              <ThreadPrimitive.ScrollToBottom className="absolute -top-12 left-1/2 inline-flex size-9 -translate-x-1/2 items-center justify-center rounded-full border border-border bg-card shadow-sm hover:bg-accent disabled:invisible" aria-label={copy.bottom} title={copy.bottom}>
                <ArrowDown size={16} />
              </ThreadPrimitive.ScrollToBottom>
              {error && <p role="alert" className="mb-2 text-sm text-destructive">{error}</p>}
              <ComposerPrimitive.Root className="flex flex-col gap-1 rounded-3xl border border-border bg-card p-2 shadow-sm focus-within:border-ring">
                <div className="flex flex-wrap gap-1 px-2 empty:hidden">
                  <ComposerPrimitive.Attachments>{({ attachment }) => (
                    <AttachmentPrimitive.Root className="flex max-w-full items-center gap-1 rounded-lg border border-border bg-muted/40 px-2 py-1 text-xs">
                      <Paperclip size={13} className="shrink-0" />
                      <span className="truncate" title={attachment.name}>{attachment.name}</span>
                      <AttachmentPrimitive.Remove className="shrink-0 rounded p-1 hover:bg-accent" aria-label={`${copy.removeAttachment} · ${attachment.name}`}><X size={12} /></AttachmentPrimitive.Remove>
                    </AttachmentPrimitive.Root>
                  )}</ComposerPrimitive.Attachments>
                </div>
                <ComposerPrimitive.Input disabled={!!unavailable || attaching} aria-label={copy.input} placeholder={copy.input} rows={2} className="max-h-40 min-w-0 resize-none bg-transparent px-3 py-2 text-base outline-none placeholder:text-muted-foreground" />
                <div className="flex items-center gap-1">
                  <input type="file" multiple accept={`${attachmentAdapter.accept},${documentTypes}`} ref={fileInput} className="hidden" onChange={(event) => {
                    void attachFiles(Array.from(event.currentTarget.files ?? []));
                    event.currentTarget.value = '';
                  }} />
                  <button type="button" disabled={attaching} onClick={() => fileInput.current?.click()} className={iconButton} aria-label={copy.attach} title={`${copy.attach}. ${copy.fileLimit}`}>
                    <Plus size={19} />
                  </button>
                  <div className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-1">{controls}</div>
                  <ThreadPrimitive.If running={false}>
                    <ComposerPrimitive.Send disabled={!!unavailable || attaching} className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-brand-solid text-white disabled:opacity-40" aria-label={copy.send} title={copy.send}>
                      <ArrowUp size={18} />
                    </ComposerPrimitive.Send>
                  </ThreadPrimitive.If>
                  <ThreadPrimitive.If running>
                    <ComposerPrimitive.Cancel className="inline-flex size-9 shrink-0 items-center justify-center rounded-full border border-border hover:bg-accent" aria-label={copy.stop} title={copy.stop}>
                      <Square size={14} />
                    </ComposerPrimitive.Cancel>
                  </ThreadPrimitive.If>
                </div>
              </ComposerPrimitive.Root>
            </div>
          </ThreadPrimitive.ViewportFooter>
        </ThreadPrimitive.Viewport>
      </ThreadPrimitive.Root>
    </AssistantRuntimeProvider>
  );
}

export function ProjectChatView({ language, view, openConnections, workspaceKey, project, initialWorkspace, initialVersion, reloadProject, onDeleteProject, agentTitleSlot }: {
  language: Language;
  workspaceKey: string;
  view: 'chat' | 'connections';
  openConnections: () => void;
  project?: ProjectStatus;
  initialWorkspace?: ChatWorkspace;
  initialVersion?: number;
  reloadProject?: () => void;
  agentTitleSlot?: HTMLElement | null;
  onDeleteProject?: (projectID: number) => Promise<void>;
}) {
  const copy = useMemo(() => labels(language), [language]);
  const [connections, setConnections] = useState<Connections>();
  const fallback = useMemo(() => initialWorkspace ?? loadChatWorkspace(`cavitate:chat-workspace:v1:${workspaceKey}`, language), []);
  const { workspace, setWorkspace, error: persistenceError, loadHistory: loadServerHistory, saveHistory: saveServerHistory, flushWorkspace } =
    useProjectWorkspace(project?.project_id, fallback, initialVersion);
  const minTreeWidth = 208;
  const maxTreeWidth = 560;
  const [treeWidth, setTreeWidth] = useState(() => {
    const stored = readChatStorage<number>('cavitate:agent-tree-width');
    return typeof stored === 'number' ? Math.max(minTreeWidth, Math.min(maxTreeWidth, stored)) : 256;
  });
  const resizeOrigin = useRef<{ x: number; width: number }>();
  const resizeLabel = language === 'ru' ? 'Ширина панели агентов' : 'Agent panel width';

  useEffect(() => {
    try { localStorage.setItem('cavitate:agent-tree-width', String(treeWidth)); } catch {}
  }, [treeWidth]);

  function resizeTree(width: number) {
    setTreeWidth(Math.max(minTreeWidth, Math.min(maxTreeWidth, width)));
  }

  const [showAgents, setShowAgents] = useState(false);
  const [mode, setMode] = useState<'agent' | 'chat'>('agent');
  const deletedChats = useRef(new Set<string>());
  const historyCache = useRef(new Map<string, ExportedMessageRepository>());
  const [readyHistory, setReadyHistory] = useState('');
  const selectionKey = `cavitate:selection:${workspaceKey}:${project?.project_id ?? 'local'}`;
  const [selection, setSelection] = useState(() => readChatStorage<{ agentId: string; chatId: string }>(selectionKey));
  const activeAgent = workspace.agents.find(agent => agent.id === selection?.agentId)
    ?? workspace.agents.find(agent => agent.id === workspace.activeAgentId) ?? workspace.agents[0];
  const activeChat = activeAgent.chats.find(chat => chat.id === selection?.chatId)
    ?? activeAgent.chats.find(chat => chat.id === workspace.activeChatId) ?? activeAgent.chats[0];
  useEffect(() => {
    try { localStorage.setItem(selectionKey, JSON.stringify({ agentId: activeAgent.id, chatId: activeChat.id })); } catch {}
  }, [selectionKey, activeAgent.id, activeChat.id]);

  function selectAgent(id: string) {
    const agent = workspace.agents.find(item => item.id === id);
    if (agent) setSelection({ agentId: id, chatId: id === activeAgent.id ? activeChat.id : agent.chats[0].id });
  }
  const { connection, model } = activeChat;
  const [models, setModels] = useState<string[]>();
  const [modelRefresh, setModelRefresh] = useState(0);
  const [error, setError] = useState('');
  const [flow, setFlow] = useState<OAuthFlow>();
  const [showAPIForm, setShowAPIForm] = useState(false);
  const [oauthMessage, setOAuthMessage] = useState('');
  const [callback, setCallback] = useState('');
  const [busy, setBusy] = useState(false);
  const chatId = activeChat.id;
  useEffect(() => {
    if (!project) return;
    let active = true;
    setReadyHistory('');
    void loadServerHistory(chatId).then((history) => {
      historyCache.current.set(chatId, history);
      if (active) setReadyHistory(chatId);
    }).catch((cause) => { if (active) setError(cause.message); });
    return () => { active = false; };
  }, [chatId, loadServerHistory, project?.project_id]);

  const historyIO = useMemo(() => ({
    load: () => historyCache.current.get(chatId),
    save: (history: ExportedMessageRepository) => {
      if (deletedChats.current.has(chatId)) return;
      historyCache.current.set(chatId, history);
      saveServerHistory(chatId, history);
      const firstUser = history.messages.find(({ message }) => message.role === 'user');
      const textTitle = firstUser?.message.content.flatMap((part) => part.type === 'text' ? [part.text] : []).join(' ').trim().replace(/\s+/g, ' ').slice(0, 65);
      const title = textTitle || (firstUser?.message.role === 'user' ? firstUser.message.attachments[0]?.name.slice(0, 65) : undefined);
      if (!title) return;
      setWorkspace((current) => {
        const agent = current.agents.find((item) => item.chats.some((chat) => chat.id === chatId && !chat.title));
        if (!agent) return current;
        return { ...current, agents: current.agents.map((item) => item === agent
          ? { ...item, chats: item.chats.map((chat) => chat.id === chatId ? { ...chat, title } : chat) }
          : item) };
      });
    },
  }), [chatId, saveServerHistory]);

  function updateChat(changes: Partial<Pick<AgentChat, 'connection' | 'model'>>) {
    setWorkspace((current) => ({
      ...current,
      agents: current.agents.map((agent) => agent.id === activeAgent.id
        ? { ...agent, chats: agent.chats.map((chat) => chat.id === chatId ? { ...chat, ...changes } : chat) }
        : agent),
    }));
  }

  function addChat(agentId: string) {
    const agent = workspace.agents.find((item) => item.id === agentId);
    if (!agent) return;
    const chat = createAgentChat(agentId === activeAgent.id ? activeChat : agent.chats[0]);
    setShowAgents(false);
    setMode('chat');
    setSelection({ agentId, chatId: chat.id });
    setWorkspace((current) => ({
      ...current,
      agents: current.agents.map((item) => item.id === agentId ? { ...item, chats: [chat, ...item.chats] } : item),
      activeAgentId: agentId,
      activeChatId: chat.id,
    }));
  }

  const [agentEditor, setAgentEditor] = useState<{mode: 'create' | 'edit'; id: string}>();
  const editorTarget = workspace.agents.find(agent => agent.id === agentEditor?.id);

  function openAgentEditor(id: string, mode: 'create' | 'edit') {
    setAgentEditor({id, mode});
  }

  function addAgent(name: string, parentId?: string, apiAlias?: string, settings?: AgentSettings) {
    setShowAgents(false);
    parentId ??= activeAgent.id;
    const parent = workspace.agents.find((agent) => agent.id === parentId);
    const chat = createAgentChat(settings ? undefined : parent?.id === activeAgent.id ? activeChat : parent?.chats[0]);
    setMode('agent');
    const agent = { id: newChatId(), name, parentId, apiAlias: apiAlias || undefined, role: 'subagent' as const, settings: settings ?? emptyAgentSettings(), chats: [chat] };
    setSelection({ agentId: agent.id, chatId: chat.id });
    setWorkspace((current) => ({
      ...current, agents: [...current.agents, agent], activeAgentId: agent.id, activeChatId: chat.id,
    }));
  }

  function updateAgent(agentId: string, name: string, apiAlias: string) {
    setWorkspace((current) => ({
      ...current,
      agents: current.agents.map((agent) => agent.id === agentId ? { ...agent, name, apiAlias: apiAlias || undefined } : agent),
    }));
  }

  function deleteAgent(agentId: string) {
    const target = workspace.agents.find((agent) => agent.id === agentId);
    const parent = workspace.agents.find((agent) => agent.id === target?.parentId);
    if (!target || !parent) return;
    const removed = new Set([agentId]);
    // Traverse the stored parent links so nested subagents are removed as well.
    const pending = [agentId];
    for (let index = 0; index < pending.length; index++) {
      for (const agent of workspace.agents) {
        if (agent.parentId === pending[index] && !removed.has(agent.id)) {
          removed.add(agent.id);
          pending.push(agent.id);
        }
      }
    }
    for (const agent of workspace.agents) {
      if (!removed.has(agent.id)) continue;
      for (const chat of agent.chats) {
        deletedChats.current.add(chat.id);
        historyCache.current.delete(chat.id);

      }
    }
    if (removed.has(activeAgent.id)) setSelection({ agentId: parent.id, chatId: parent.chats[0].id });
    setWorkspace((current) => ({
      ...current,
      links: (current.links ?? []).filter((link) => !removed.has(link.source) && !removed.has(link.target)),
      agents: current.agents.filter((agent) => !removed.has(agent.id)),
      activeAgentId: removed.has(current.activeAgentId) ? parent.id : current.activeAgentId,
      activeChatId: removed.has(current.activeAgentId) ? parent.chats[0].id : current.activeChatId,
    }));
  }

  function renameChat(agentId: string, id: string, title: string) {
    setWorkspace((current) => ({
      ...current,
      agents: current.agents.map((agent) => agent.id === agentId
        ? { ...agent, chats: agent.chats.map((chat) => chat.id === id ? { ...chat, title } : chat) }
        : agent),
    }));
  }

  function deleteChat(agentId: string, id: string) {
    const agent = workspace.agents.find((item) => item.id === agentId);
    const removed = agent?.chats.find((chat) => chat.id === id);
    if (!agent || !removed) return;
    // The old thread's cleanup can still emit a final history snapshot.
    deletedChats.current.add(id);
    historyCache.current.delete(id);

    const remaining = agent.chats.filter((chat) => chat.id !== id);
    const chats = remaining.length ? remaining : [createAgentChat(removed)];
    if (activeChat.id === id) setSelection({ agentId, chatId: chats[0].id });
    setWorkspace((current) => ({
      ...current,
      activeChatId: current.activeChatId === id ? chats[0].id : current.activeChatId,
      agents: current.agents.map((item) => item.id === agentId ? { ...item, chats } : item),
    }));
  }

  useEffect(() => {
    const controller = new AbortController();
    request<Connections>('/connections', { signal: controller.signal }).then(setConnections).catch((cause) => {
      if (!controller.signal.aborted) setError(cause.message);
    });
    return () => controller.abort();
  }, []);

  const choices = connections?.connections ?? [];
  const activeConnection = choices.some((item) => String(item.id) === connection) ? connection : '';

  useEffect(() => {
    setModels(undefined);
    if (!activeConnection) return;
    const controller = new AbortController();
    request<string[]>(`/connections/${activeConnection}/models`, { signal: controller.signal })
      .then(setModels).catch((cause) => {
        if (!controller.signal.aborted) setError(cause.message);
      });
    return () => controller.abort();
  }, [activeConnection, modelRefresh]);

  useEffect(() => {
    if (!flow) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      if (!flow || controller.signal.aborted) return;
      try {
        const { status, connection_id } = await request<{ status: string; connection_id?: number }>(
          `/oauth/status?state=${encodeURIComponent(flow.state)}`, { signal: controller.signal },
        );
        if (controller.signal.aborted) return;
        if (status === 'wait') {
          timer = setTimeout(poll, 1800);
          return;
        }
        if (status === 'ok' && connection_id) {
          const updated = await request<Connections>('/connections', { signal: controller.signal });
          setConnections(updated);
          setWorkspace((current) => ({
            ...current,
            agents: current.agents.map((agent) => agent.chats.some((chat) => chat.id === flow.chatId)
              ? { ...agent, chats: agent.chats.map((chat) => chat.id === flow.chatId ? { ...chat, connection: String(connection_id), model: '' } : chat) }
              : agent),
          }));
        }
        setOAuthMessage(status === 'ok' ? copy.connected : copy.oauthError);
        setFlow(undefined);
        setCallback('');
      } catch (cause) {
        if (!controller.signal.aborted) {
          setError((cause as Error).message);
          setFlow(undefined);
        }
      }
    }
    timer = setTimeout(poll, 1800);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [flow, copy.connected, copy.oauthError]);

  async function act(action: () => Promise<void>) {
    setError('');
    setBusy(true);
    try {
      await action();
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    void act(async () => {
      const saved = await post<Connection>('/connections', Object.fromEntries(data));
      setConnections(await request<Connections>('/connections'));
      updateChat({ connection: String(saved.id), model: '' });
      form.reset();
      setShowAPIForm(false);
    });
  }

  function removeConnection(item: Connection) {
    const confirmed = window.confirm(language === 'ru' ? `Удалить подключение «${item.name}»?` : `Delete connection “${item.name}”?`);
    if (!confirmed) return;
    void act(async () => {
      await request(`/connections/${item.id}`, { method: 'DELETE' });
      setConnections(await request<Connections>('/connections'));
    });
  }

  const selector = 'flex max-w-[min(9rem,27vw)] items-center gap-1 rounded-full border border-border px-2 py-1.5 text-xs hover:bg-accent sm:max-w-48 sm:px-3 sm:text-sm';
  const modelChoices = model && !models?.includes(model) ? [model, ...(models ?? [])] : models ?? [];
  const composerControls = <>
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" className={selector} aria-label={copy.chooseConnection} title={copy.chooseConnection}>
          <span className="truncate">{choices.find((choice) => String(choice.id) === activeConnection)?.name ?? copy.provider}</span><ChevronDown size={13} className="shrink-0" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="max-h-72 min-w-44 overflow-y-auto">
        <DropdownMenuLabel>{copy.chooseConnection}</DropdownMenuLabel>
        {choices.map((choice) => <DropdownMenuItem key={choice.id} onSelect={() => {
          if (String(choice.id) !== activeConnection) {
            setError('');
            updateChat({ connection: String(choice.id), model: '' });
          }
        }}>
          <span className="flex-1 truncate">{choice.name}</span>{String(choice.id) === activeConnection && <Check size={15} />}
        </DropdownMenuItem>)}
        {!choices.length && <DropdownMenuItem onSelect={openConnections}>{copy.setup}</DropdownMenuItem>}
      </DropdownMenuContent>
    </DropdownMenu>
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" className={selector} aria-label={copy.chooseModel} title={copy.chooseModel}>
          <span className="truncate">{model || (language === 'ru' ? 'Модель' : 'Model')}</span><ChevronDown size={13} className="shrink-0" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="max-h-72 min-w-44 overflow-y-auto">
        <DropdownMenuLabel>{copy.chooseModel}</DropdownMenuLabel>
        {modelChoices.map((item) => <DropdownMenuItem key={item} onSelect={() => updateChat({ model: item })}>
          <span className="flex-1 truncate">{item}</span>{item === model && <Check size={15} />}
        </DropdownMenuItem>)}
        {!activeConnection && <DropdownMenuLabel className="font-normal text-muted-foreground">{copy.chooseConnection}</DropdownMenuLabel>}
        {activeConnection && <DropdownMenuItem onSelect={() => {
          setError('');
          setModelRefresh((value) => value + 1);
        }}>{copy.reload}</DropdownMenuItem>}
      </DropdownMenuContent>
    </DropdownMenu>
  </>;

  if (view === 'connections') {
    const ru = language === 'ru';
    const apiConnections = choices.filter(item => !item.provider);
    const oauthCount = choices.length - apiConnections.length;
    const card = 'rounded-2xl border border-border bg-card p-5 shadow-sm';
    const iconButton = 'rounded-lg p-2 text-muted-foreground hover:bg-destructive/10 hover:text-destructive disabled:opacity-50';

    return <section className="mx-auto w-full max-w-6xl space-y-6 px-2 pb-8 sm:px-4">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="mb-2 flex items-center gap-2 text-sm font-medium text-muted-foreground">
            <Link2 size={16} aria-hidden="true" /> Cavitate
          </div>
          <h1 className="text-3xl font-semibold tracking-tight">{copy.connections}</h1>
          <p className="mt-2 max-w-xl text-sm text-muted-foreground">{ru
            ? 'Подключайте модели для чатов, агентов и сценариев.'
            : 'Connect models for chats, agents and workflows.'}</p>
        </div>
        <button type="button" className={`${button} inline-flex items-center gap-2`} disabled={busy}
          onClick={() => void act(async () => setConnections(await request<Connections>('/connections')))}>
          <RefreshCw size={15} aria-hidden="true" /> {ru ? 'Обновить' : 'Refresh'}
        </button>
      </header>

      {error && <p role="alert" className="rounded-xl border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive">{error}</p>}
      {oauthMessage && <p role="status" className="rounded-xl border border-border bg-card p-3 text-sm">{oauthMessage}</p>}

      <Tabs defaultValue="oauth">
        <TabsList aria-label={copy.connections} className="mb-3 grid h-auto w-full grid-cols-2 gap-1 rounded-xl p-1 sm:flex sm:w-fit">
          <TabsTrigger value="oauth" className="min-w-0 gap-1 px-2 py-2 whitespace-normal sm:gap-2 sm:px-3">
            {ru ? 'Вход через OAuth' : 'OAuth sign-in'}
            <span className="rounded-full bg-background px-1.5 text-xs text-muted-foreground">{oauthCount}</span>
          </TabsTrigger>
          <TabsTrigger value="api" className="min-w-0 gap-1 px-2 py-2 whitespace-normal sm:gap-2 sm:px-3">
            {ru ? 'Подключения API' : 'API connections'}
            <span className="rounded-full bg-background px-1.5 text-xs text-muted-foreground">{apiConnections.length}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="oauth" className="space-y-4">
          <div className="flex gap-3 rounded-xl border border-sky-500/20 bg-sky-500/5 p-4">
            <KeyRound size={18} className="mt-0.5 shrink-0 text-sky-600 dark:text-sky-300" aria-hidden="true" />
            <div>
              <p className="text-sm font-medium">{ru ? 'Войдите в аккаунт провайдера' : 'Sign in to your provider account'}</p>
              <p className="mt-1 text-sm text-muted-foreground">{ru
                ? 'Выберите провайдера и откройте ссылку для входа. Сохранённое подключение появится в списках моделей Cavitate.'
                : 'Choose a provider and open its sign-in link. The saved connection will appear in Cavitate’s model pickers.'}</p>
            </div>
          </div>
          <div className="grid items-start gap-4 lg:grid-cols-2">
            {oauthProviders.map(({ id, name, icon: Icon, tone }) => {
              const accounts = choices.filter(item => item.provider === id);
              const login = flow?.provider === id ? flow : undefined;
              return <article key={id} className={`${card} space-y-4`}>
                <div className="flex items-center gap-3">
                  <div className={`grid size-11 shrink-0 place-items-center rounded-xl ${tone}`}>
                    <Icon size={22} aria-hidden="true" />
                  </div>
                  <div className="min-w-0">
                    <h2 className="text-base font-semibold">{name}</h2>
                    <p className="text-xs text-muted-foreground">{ru ? 'Подключений' : 'Saved connections'} · {accounts.length}</p>
                  </div>
                </div>
                {accounts.length > 0 && <ul className="divide-y divide-border rounded-xl border border-border">
                  {accounts.map(item => <li key={item.id} className="flex items-center justify-between gap-2 py-1 pr-1 pl-3">
                    <span className="min-w-0 break-words text-sm">{item.name}</span>
                    <button type="button" className={iconButton} disabled={busy} title={copy.remove}
                      aria-label={`${copy.remove} ${item.name}`} onClick={() => removeConnection(item)}>
                      <Trash2 size={15} aria-hidden="true" />
                    </button>
                  </li>)}
                </ul>}
                {login ? <div className="space-y-3 rounded-xl border border-border bg-background p-4">
                  <a href={login.url} target="_blank" rel="noreferrer" className={`${primary} inline-flex items-center gap-2`}>
                    {copy.open} <ExternalLink size={14} aria-hidden="true" />
                  </a>
                  <p role="status" className="text-sm text-muted-foreground">{copy.waiting}</p>
                  {login.user_code
                    ? <p className="text-sm">{copy.deviceCode} <code className="select-all rounded bg-muted px-2 py-1 font-semibold">{login.user_code}</code></p>
                    : <form className="space-y-3" onSubmit={event => {
                        event.preventDefault();
                        void act(async () => {
                          await post('/oauth/callback', { provider: login.provider, state: login.state, redirect_url: callback });
                          setCallback('');
                        });
                      }}>
                        <p className="text-xs text-muted-foreground">{copy.callbackHelp}</p>
                        <label className="grid gap-1 text-sm">{copy.callback}
                          <input className={field} type="url" value={callback} onChange={event => setCallback(event.target.value)} autoComplete="off" required />
                        </label>
                        <button className={button} disabled={busy}>{copy.finish}</button>
                      </form>}
                  <button type="button" className={button} disabled={busy} onClick={() => {
                    setFlow(undefined);
                    setCallback('');
                  }}>{copy.cancel}</button>
                </div> : <button type="button" className={`${primary} flex w-full items-center justify-center gap-2`}
                  disabled={busy || !!flow} onClick={() => void act(async () => {
                    setOAuthMessage('');
                    const response = await post<Omit<OAuthFlow, 'provider' | 'chatId'>>('/oauth/start', { provider: id });
                    setFlow({ ...response, provider: id, chatId });
                  })}>
                  <Plus size={16} aria-hidden="true" /> {ru ? 'Добавить аккаунт' : 'Add account'}
                  <span className="sr-only"> · {name}</span>
                </button>}
              </article>;
            })}
          </div>
        </TabsContent>

        <TabsContent value="api" className="space-y-4">
          <div className={`${card} flex flex-wrap items-center justify-between gap-4`}>
            <div>
              <h2 className="font-semibold">{ru ? 'API-подключения' : 'API connections'}</h2>
              <p className="mt-1 text-sm text-muted-foreground">{ru
                ? 'Локальные и удалённые OpenAI-совместимые серверы.'
                : 'Local and remote OpenAI-compatible endpoints.'}</p>
            </div>
            <button type="button" className={`${primary} inline-flex items-center gap-2`} disabled={busy}
              aria-expanded={showAPIForm} onClick={() => setShowAPIForm(value => !value)}>
              <Plus size={16} aria-hidden="true" /> {copy.newConnection}
            </button>
            {showAPIForm && <form className="grid w-full gap-3 border-t border-border pt-4 sm:grid-cols-2" onSubmit={save}>
              <label className="grid gap-1 text-sm">{copy.name}<input className={field} name="name" required maxLength={100} /></label>
              <label className="grid gap-1 text-sm">{copy.url}<input className={field} type="url" name="base_url" placeholder="http://127.0.0.1:11434/v1" required /></label>
              <label className="grid gap-1 text-sm">{copy.key}<input className={field} type="password" name="api_key" autoComplete="new-password" /></label>
              <div className="flex flex-wrap items-end gap-2">
                <button className={primary} disabled={busy}>{copy.save}</button>
                <button className={button} type="button" disabled={busy} onClick={() => setShowAPIForm(false)}>{copy.cancel}</button>
              </div>
            </form>}
          </div>
          {apiConnections.length > 0 ? <div className="grid gap-4 lg:grid-cols-2">
            {apiConnections.map(item => <article key={item.id} className={`${card} flex items-start gap-3`}>
              <div className="grid size-10 shrink-0 place-items-center rounded-xl bg-sky-500/10 text-sky-600 dark:text-sky-300">
                <Link2 size={20} aria-hidden="true" />
              </div>
              <div className="min-w-0 flex-1">
                <h3 className="break-words font-medium">{item.name}</h3>
                <p className="mt-1 break-all font-mono text-xs text-muted-foreground">{item.base_url}</p>
              </div>
              <button type="button" className={iconButton} disabled={busy} title={copy.remove}
                aria-label={`${copy.remove} ${item.name}`} onClick={() => removeConnection(item)}>
                <Trash2 size={16} aria-hidden="true" />
              </button>
            </article>)}
          </div> : connections && <p className="rounded-xl border border-dashed border-border p-6 text-center text-sm text-muted-foreground">
            {ru ? 'API-подключений пока нет.' : 'No API connections yet.'}
          </p>}
        </TabsContent>
      </Tabs>
    </section>;
  }

  return (
    <section className="flex min-h-0 flex-1 flex-col">
      {agentEditor && editorTarget && <AgentEditorDialog key={`${agentEditor.mode}:${editorTarget.id}`}
        ru={language === 'ru'} agents={workspace.agents}
        agent={agentEditor.mode === 'edit' ? editorTarget : undefined}
        parent={agentEditor.mode === 'create' ? editorTarget : undefined}
        onClose={() => setAgentEditor(undefined)}
        onSave={(name, alias) => {
          if (agentEditor.mode === 'edit') updateAgent(editorTarget.id, name, alias);
          else addAgent(name, editorTarget.id, alias);
          setAgentEditor(undefined);
        }}/>}
      {error && <p role="alert" className="px-4 text-sm text-destructive">{error}</p>}
      {persistenceError && <div role="alert" className="flex gap-2 px-4 py-2 text-sm text-destructive">
        <span>{persistenceError}</span><button className={button} onClick={reloadProject}>{language === 'ru' ? 'Перезагрузить проект' : 'Reload project'}</button>
      </div>}
      <div className="flex min-h-0 flex-1 flex-col md:flex-row">
        <div className={`relative shrink-0 md:w-[var(--agent-tree-width)] md:max-w-[55%] ${showAgents ? 'max-h-64 overflow-y-auto md:max-h-none md:overflow-visible' : 'hidden md:block'}`}
             style={{ '--agent-tree-width': `${treeWidth}px` } as CSSProperties}>
          <AgentChatTree language={language} workspace={{ ...workspace, activeAgentId: activeAgent.id, activeChatId: activeChat.id }} onAddChat={addChat} onAddAgent={id => openAgentEditor(id, 'create')}
            onRenameChat={renameChat} onDeleteChat={deleteChat}
            onEditAgent={id => openAgentEditor(id, 'edit')} onDeleteAgent={deleteAgent}
            onOpenAgent={(id) => {
              selectAgent(id);
              setMode('agent'); setShowAgents(false);
            }}
            onSelect={(agentId, selectedChatId) => {
              setSelection({ agentId, chatId: selectedChatId });
              setShowAgents(false); setMode('chat');
            }}
          />
          <div role="separator" aria-orientation="vertical" aria-label={resizeLabel} title={resizeLabel}
               aria-valuemin={minTreeWidth} aria-valuemax={maxTreeWidth} aria-valuenow={treeWidth} tabIndex={0}
               className="absolute inset-y-0 -right-1 z-10 hidden w-2 touch-none cursor-col-resize hover:bg-primary/30 focus-visible:bg-primary/30 md:block"
               onPointerDown={event => {
                 if (event.button !== 0 || !event.isPrimary) return;
                 event.preventDefault();
                 event.currentTarget.focus();
                 event.currentTarget.setPointerCapture(event.pointerId);
                 resizeOrigin.current = { x: event.clientX, width: event.currentTarget.parentElement!.clientWidth };
               }}
               onPointerMove={event => {
                 const origin = resizeOrigin.current;
                 if (origin && event.currentTarget.hasPointerCapture(event.pointerId)) {
                   resizeTree(origin.width + event.clientX - origin.x);
                 }
               }}
               onLostPointerCapture={() => { resizeOrigin.current = undefined; }}
               onKeyDown={event => {
                 const widths: Record<string, number> = {
                   ArrowLeft: treeWidth - 16, ArrowRight: treeWidth + 16, Home: minTreeWidth, End: maxTreeWidth,
                 };
                 if (!Object.hasOwn(widths, event.key)) return;
                 event.preventDefault();
                 resizeTree(widths[event.key]);
               }} />
        </div>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          {agentTitleSlot && createPortal(
            <h1 className="truncate text-xl font-bold uppercase leading-tight md:text-2xl" title={activeAgent.name}>
              {activeAgent.name}
            </h1>,
            agentTitleSlot,
          )}
          <div className="shrink-0 px-4 pt-2 md:hidden">
            <button className={button} aria-expanded={showAgents} onClick={() => setShowAgents(!showAgents)}>{copy.agents}</button>
          </div>
          {project && mode === 'agent' && <AgentProjectPanel language={language} project={project} workspace={workspace} agent={activeAgent}
            onChange={setWorkspace} onAddSubagent={addAgent} onCreateAgent={id => openAgentEditor(id, 'create')}
            onEditAgent={id => openAgentEditor(id, 'edit')} onDeleteProject={onDeleteProject}
            onSelect={selectAgent} />}
          <div className={mode === 'chat' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}>
            {readyHistory === chatId && <Chat key={chatId} language={language} controls={activeAgent.settings?.executionMode === 'workflow' ? <span className="px-2 text-xs text-muted-foreground">{language === 'ru' ? 'По сценарию' : 'Workflow'}</span> : composerControls} workflowMode={!!project && activeAgent.settings?.executionMode === 'workflow'} copy={copy} connection={activeConnection} model={model}
              loadHistory={historyIO.load} saveHistory={historyIO.save}
              projectID={project?.project_id} agentID={activeAgent.id} chatID={chatId} beforeSend={flushWorkspace}
              unavailable={activeConnection && model ? '' : models?.length === 0 ? copy.emptyModels : copy.select}
            />}
          </div>
        </div>
      </div>
    </section>
  );
}

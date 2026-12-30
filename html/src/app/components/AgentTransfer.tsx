import {useRef, useState} from 'react';
import {Download, Upload} from 'lucide-react';
import {Tooltip, TooltipContent, TooltipTrigger} from './ui/tooltip';
import {emptyAgentSettings, type AgentSettings, type ChatAgent} from './AgentChatTree';

const button = 'inline-flex size-10 items-center justify-center rounded-xl border border-border bg-card text-sm hover:bg-accent disabled:opacity-50';
const format = 'cavitate-agent';
const maxFileBytes = 512 * 1024;

export function AgentTransfer({agent, canImport, ru, onImport}: {
    agent: ChatAgent;
    canImport: boolean;
    ru: boolean;
    onImport: (name: string, settings: AgentSettings) => void;
}) {
    const input = useRef<HTMLInputElement>(null);
    const [error, setError] = useState('');
    const [reading, setReading] = useState(false);

    function exportAgent() {
        const data = {
            format, version: 1, name: agent.name,
            prompt: agent.settings?.prompt ?? '', soul: agent.settings?.soul ?? '',
        };
        const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], {type: 'application/json'}));
        const link = document.createElement('a');
        link.href = url;
        link.download = `cavitate-agent-${agent.id.replace(/[^a-z0-9_-]/gi, '-')}.json`;
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
    }

    async function importAgent(file: File) {
        setError('');
        setReading(true);
        try {
            if (file.size > maxFileBytes) throw new Error(ru ? 'Файл больше 512 КиБ.' : 'File exceeds 512 KiB.');
            const data = JSON.parse(await file.text());
            const encoder = new TextEncoder();
            if (data?.format !== format || data.version !== 1 ||
                typeof data.name !== 'string' || !data.name.trim() || encoder.encode(data.name.trim()).length > 240 ||
                typeof data.prompt !== 'string' || encoder.encode(data.prompt).length > 64 * 1024 ||
                (data.soul !== undefined && (typeof data.soul !== 'string' || encoder.encode(data.soul).length > 16 * 1024))) {
                throw new Error(ru ? 'Ожидается файл агента Cavitate версии 1.' : 'Expected a Cavitate agent file, version 1.');
            }
            onImport(data.name.trim(), {...emptyAgentSettings(), prompt: data.prompt, soul: data.soul});
        } catch (cause) {
            setError(cause instanceof SyntaxError
                ? (ru ? 'Некорректный JSON.' : 'Invalid JSON.')
                : (cause instanceof Error ? cause.message : String(cause)));
        } finally {
            setReading(false);
        }
    }

    return <>
        <input ref={input} type="file" accept=".json,application/json" className="hidden" onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) void importAgent(file);
        }} />
        <Tooltip>
            <TooltipTrigger asChild>
                <button type="button" className={button} aria-label={ru ? 'Экспорт агента' : 'Export agent'} onClick={exportAgent}>
                    <Download className="size-5" aria-hidden="true"/>
                </button>
            </TooltipTrigger>
            <TooltipContent side="top" sideOffset={10}>{ru ? 'Экспорт агента' : 'Export agent'}</TooltipContent>
        </Tooltip>
        <Tooltip>
            <TooltipTrigger asChild>
                <span className="inline-flex" tabIndex={!canImport || reading ? 0 : undefined}>
                    <button type="button" className={button} aria-label={ru ? 'Импорт агента' : 'Import agent'}
                            disabled={!canImport || reading} onClick={() => input.current?.click()}>
                        <Upload className="size-5" aria-hidden="true"/>
                    </button>
                </span>
            </TooltipTrigger>
            <TooltipContent side="top" sideOffset={10}>{ru ? 'Импорт агента' : 'Import agent'}</TooltipContent>
        </Tooltip>
        {error && <p role="alert" className="basis-full text-sm text-destructive">{error}</p>}
    </>;
}

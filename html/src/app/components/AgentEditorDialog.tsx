import {useId, useState} from 'react';
import {AgentAPIIdentifier, agentAPIIdentifierError, suggestAgentAPIIdentifier} from './AgentAPIIdentifier';
import type {ChatAgent} from './AgentChatTree';
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle} from './ui/dialog';

export function AgentEditorDialog({ru, agents, agent, parent, onClose, onSave}: {
    ru: boolean;
    agents: ChatAgent[];
    agent?: ChatAgent;
    parent?: ChatAgent;
    onClose: () => void;
    onSave: (name: string, apiAlias: string) => void;
}) {
    const nameID = useId();
    const [name, setName] = useState(agent?.name ?? '');
    const [customAlias, setCustomAlias] = useState(agent ? agent.apiAlias ?? '' : undefined);
    const alias = customAlias ?? suggestAgentAPIIdentifier(name, agents);
    const aliasError = agentAPIIdentifierError(alias, agents, ru, agent?.id);
    const title = agent ? (ru ? 'Редактировать агента' : 'Edit agent') : (ru ? 'Добавить субагента' : 'Add subagent');

    return <Dialog open onOpenChange={open => {if (!open) onClose();}}>
        <DialogContent>
            <DialogHeader>
                <DialogTitle>{title}</DialogTitle>
                <DialogDescription>
                    {agent
                        ? (ru ? 'API-идентификатор используется в адресе вызова. Пустое поле возвращает исходный ID.'
                              : 'The API identifier is used in the completion URL. Leave it blank to use the original ID.')
                        : (ru ? `Новый субагент для «${parent?.name}».` : `New subagent for “${parent?.name}”.`)}
                </DialogDescription>
            </DialogHeader>
            <form className="space-y-4" onSubmit={event => {
                event.preventDefault();
                if (name.trim() && !aliasError) onSave(name.trim(), alias);
            }}>
                <div className="grid gap-1 text-sm">
                    <label htmlFor={nameID}>{ru ? 'Имя агента' : 'Agent name'}</label>
                    <input id={nameID} required maxLength={60} value={name} onChange={event => setName(event.target.value)}
                        className="w-full rounded-lg border border-border bg-background px-2 py-1.5 text-sm"/>
                </div>
                <AgentAPIIdentifier value={alias} onChange={setCustomAlias} ru={ru} error={aliasError} placeholder={agent?.id}/>
                <DialogFooter>
                    <button type="button" className="rounded-xl border border-border px-4 py-2 text-sm hover:bg-accent"
                        onClick={onClose}>{ru ? 'Отмена' : 'Cancel'}</button>
                    <button className="rounded-xl bg-brand-solid px-4 py-2 text-sm text-white disabled:opacity-50"
                        disabled={!name.trim() || !!aliasError}>
                        {agent ? (ru ? 'Сохранить' : 'Save') : (ru ? 'Добавить' : 'Add')}
                    </button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>;
}

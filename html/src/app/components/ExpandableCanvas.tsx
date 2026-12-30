import {useEffect, useState, type ReactNode} from 'react';
import {Maximize2, Minimize2} from 'lucide-react';
import {TooltipIconButton} from './ui/tooltip-icon-button';

/** Expand the existing editor without remounting its graph or losing its draft. */
export function ExpandableCanvas({ru, className, children}: {
    ru: boolean;
    className: string;
    children: (toggle: ReactNode, expanded: boolean) => ReactNode;
}) {
    const [expanded, setExpanded] = useState(false);
    useEffect(() => {
        if (!expanded) return;
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        function onKeyDown(event: KeyboardEvent) {
            if (event.key !== 'Escape' || event.defaultPrevented) return;
            // Let a dialog above the editor handle Escape first.
            if (document.querySelector('[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]')) return;
            setExpanded(false);
        }
        document.addEventListener('keydown', onKeyDown);
        return () => {
            document.body.style.overflow = previousOverflow;
            document.removeEventListener('keydown', onKeyDown);
        };
    }, [expanded]);
    const toggle = <TooltipIconButton
        label={expanded ? (ru ? 'Вернуть обычный размер' : 'Restore normal size') : (ru ? 'Развернуть на весь экран' : 'Expand to full screen')}
        aria-expanded={expanded} onClick={() => setExpanded(value => !value)}>
        {expanded ? <Minimize2 aria-hidden="true"/> : <Maximize2 aria-hidden="true"/>}
    </TooltipIconButton>;
    return <div className={expanded ? 'fixed inset-0 z-40 flex min-h-0 flex-col bg-background' : className}>
        {children(toggle, expanded)}
    </div>;
}

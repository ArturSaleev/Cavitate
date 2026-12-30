import {forwardRef, type ComponentPropsWithoutRef} from 'react';
import {Tooltip, TooltipContent, TooltipTrigger} from './tooltip';
import {cn} from './utils';

type TooltipIconButtonProps = Omit<ComponentPropsWithoutRef<'button'>, 'aria-label'> & {
  label: string;
  side?: ComponentPropsWithoutRef<typeof TooltipContent>['side'];
};

/** Icon action with a visible tooltip and the same accessible name. */
export const TooltipIconButton = forwardRef<HTMLButtonElement, TooltipIconButtonProps>(
  function TooltipIconButton({label, side = 'bottom', className, disabled, children, type = 'button', ...props}, ref) {
    const action = <button {...props} ref={ref} type={type} disabled={disabled} aria-label={label}
      className={cn('inline-flex size-10 shrink-0 items-center justify-center rounded-xl border border-border bg-card text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 [&_svg]:size-5 [&_svg]:shrink-0', className)}>
      {children}
    </button>;
    return <Tooltip>
      <TooltipTrigger asChild>
        {disabled ? <span className="inline-flex shrink-0" tabIndex={0} aria-label={label}>{action}</span> : action}
      </TooltipTrigger>
      <TooltipContent side={side} sideOffset={8}>{label}</TooltipContent>
    </Tooltip>;
  },
);

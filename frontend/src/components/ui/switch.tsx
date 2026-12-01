import * as React from 'react';
import * as SwitchPrimitive from '@radix-ui/react-switch';
import { cn } from '../../lib/utils';

export const Switch = React.forwardRef<
  React.ElementRef<typeof SwitchPrimitive.Root>,
  React.ComponentPropsWithoutRef<typeof SwitchPrimitive.Root>
>(({ className, ...props }, ref) => (
  <SwitchPrimitive.Root
    ref={ref}
    className={cn(
      'peer inline-flex h-[22px] w-[38px] shrink-0 cursor-default items-center rounded-full p-[2px] outline-none',
      'transition-colors duration-200 ease-out-quint',
      'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-950/25',
      'disabled:cursor-not-allowed disabled:opacity-50',
      'data-[state=checked]:bg-ink data-[state=unchecked]:bg-zinc-200',
      className,
    )}
    {...props}
  >
    <SwitchPrimitive.Thumb
      className={cn(
        'pointer-events-none block size-[18px] rounded-full bg-white shadow-[0_1px_3px_rgb(9_9_11/0.2)]',
        'transition-transform duration-200 ease-out-quint',
        'data-[state=checked]:translate-x-4 data-[state=unchecked]:translate-x-0',
      )}
    />
  </SwitchPrimitive.Root>
));
Switch.displayName = SwitchPrimitive.Root.displayName;

import * as React from 'react';
import { cn } from '../../lib/utils';

export function Kbd({ className, ...props }: React.HTMLAttributes<HTMLElement>) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 select-none items-center justify-center rounded-[5px] border border-hairline bg-white px-1',
        'font-sans text-meta font-medium text-zinc-500 shadow-[0_1px_0_rgb(9_9_11/0.06)]',
        className,
      )}
      {...props}
    />
  );
}

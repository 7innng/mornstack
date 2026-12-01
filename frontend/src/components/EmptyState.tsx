import type { ReactNode } from 'react';
import { cn } from '../lib/utils';
import { BrandMark } from './BrandMark';

interface Props {
  title: string;
  hint?: ReactNode;
  action?: ReactNode;
  className?: string;
}

export function EmptyState({ title, hint, action, className }: Props) {
  return (
    <div className={cn('flex flex-col items-center text-center animate-blur-in', className)}>
      <span className="flex size-11 items-center justify-center rounded-xl border border-hairline bg-white text-zinc-300 shadow-card">
        <BrandMark className="size-5" />
      </span>
      <p className="mt-4 font-display text-title font-semibold text-ink">{title}</p>
      {hint && <p className="mt-1 text-ui text-zinc-500">{hint}</p>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

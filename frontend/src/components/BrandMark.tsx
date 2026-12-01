import { cn } from '../lib/utils';

/** Mornstack mark: three stacked bars, widening toward the base. */
export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 18 18" fill="currentColor" aria-hidden className={cn('size-[18px] shrink-0', className)}>
      <rect x="4.5" y="3.2" width="9" height="1.8" rx="0.9" />
      <rect x="3" y="6.6" width="12" height="2" rx="1" />
      <rect x="2" y="10" width="14" height="4" rx="1.6" />
    </svg>
  );
}

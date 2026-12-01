import { cn } from '../lib/utils';

interface Props {
  value: number;
  total: number;
  size?: number;
  className?: string;
}

/**
 * Progress glyph: a hairline ring with a pie that fills clockwise (reads as
 * "done so far", never as a loading spinner); becomes a solid ink disc with a
 * check when complete.
 */
export function ProgressRing({ value, total, size = 16, className }: Props) {
  const pct = total > 0 ? Math.min(1, value / total) : 0;
  const complete = total > 0 && value >= total;
  // Pie drawn as a circle of radius R/2 stroked R wide (viewBox units, 16 = size).
  const pieR = 4.25;
  const pieC = Math.PI * pieR;

  return (
    <span className={cn('relative inline-flex shrink-0', className)} style={{ width: size, height: size }}>
      <svg width={size} height={size} viewBox="0 0 16 16" aria-hidden>
        <circle cx="8" cy="8" r="7" fill="none" strokeWidth="1.5" className="stroke-zinc-300" />
        <circle
          cx="8"
          cy="8"
          r={pieR / 2}
          fill="none"
          strokeWidth={pieR}
          strokeDasharray={pieC}
          strokeDashoffset={pieC * (1 - pct)}
          transform="rotate(-90 8 8)"
          className="stroke-ink transition-[stroke-dashoffset] duration-700 ease-out-quint"
        />
      </svg>
      <span
        aria-hidden
        className={cn(
          'absolute inset-0 flex items-center justify-center rounded-full bg-ink text-white transition-[opacity,transform] duration-300 ease-out-quint',
          complete ? 'scale-100 opacity-100' : 'scale-50 opacity-0',
        )}
      >
        <svg viewBox="0 0 12 12" className="size-[62%]">
          <path d="M2.6 6.3 5 8.6l4.4-5" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </span>
    </span>
  );
}

import { useLayoutEffect, useRef, useState } from 'react';
import * as CheckboxPrimitive from '@radix-ui/react-checkbox';
import { cn } from '../lib/utils';

interface Props {
  number: number;
  done: boolean;
  isNext: boolean;
  blocked: boolean;
  saving?: boolean;
  onCheckedChange: (done: boolean) => void;
}

/** Numbered step node on the task rail. Built on the Radix checkbox. */
export function StepCheck({ number, done, isNext, blocked, saving = false, onCheckedChange }: Props) {
  const prevDone = useRef(done);
  const [drawing, setDrawing] = useState(false);

  // Draw the check only when it flips on while mounted — not on first paint.
  useLayoutEffect(() => {
    if (done && !prevDone.current) {
      setDrawing(true);
      const t = window.setTimeout(() => setDrawing(false), 600);
      prevDone.current = done;
      return () => window.clearTimeout(t);
    }
    prevDone.current = done;
  }, [done]);

  return (
    <CheckboxPrimitive.Root
      checked={done}
      aria-busy={saving || undefined}
      onCheckedChange={(c) => {
        if (saving) return;
        onCheckedChange(c === true);
      }}
      aria-label={done ? `取消完成第 ${number} 项` : `完成第 ${number} 项`}
      className={cn(
        'group/check relative flex size-7 shrink-0 items-center justify-center rounded-full border outline-none',
        'text-meta font-semibold tabular-nums',
        'transition-[background-color,border-color,color,box-shadow,transform] duration-200 ease-out active:scale-90',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-950/25',
        saving && 'cursor-wait opacity-75',
        done
          ? 'border-emerald-600 bg-emerald-600 text-white shadow-xs'
          : isNext
            ? 'border-ink bg-ink text-white shadow-[0_0_0_3px_rgb(17_24_39/0.10)]'
            : blocked
              ? 'border-amber-300 bg-amber-50 text-amber-700 hover:border-amber-400 hover:bg-amber-100/70'
              : 'border-zinc-300 bg-zinc-50 text-zinc-700 hover:border-zinc-500 hover:bg-white hover:text-ink',
      )}
    >
      <span
        className={cn(
          'transition-[opacity,transform] duration-150 ease-out',
          done ? 'scale-50 opacity-0' : 'group-hover/check:scale-75 group-hover/check:opacity-0',
        )}
      >
        {number}
      </span>
      <svg
        viewBox="0 0 12 12"
        aria-hidden
        className={cn(
          'absolute size-3 transition-opacity duration-150',
          done
            ? 'opacity-100'
            : isNext
              ? 'text-white/90 opacity-0 group-hover/check:opacity-100'
              : 'text-zinc-500 opacity-0 group-hover/check:opacity-100',
        )}
      >
        <path
          d="M2.6 6.3 5 8.6l4.4-5"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
          strokeLinejoin="round"
          pathLength={1}
          className={cn(drawing && '[stroke-dasharray:1] animate-draw')}
        />
      </svg>
    </CheckboxPrimitive.Root>
  );
}

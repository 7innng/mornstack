import * as React from 'react';
import * as ToggleGroupPrimitive from '@radix-ui/react-toggle-group';
import { cn } from '../../lib/utils';

export interface SegmentedOption<T extends string> {
  value: T;
  label: React.ReactNode;
  title?: string;
}

interface SegmentedProps<T extends string> {
  value: T;
  onValueChange: (value: T) => void;
  options: ReadonlyArray<SegmentedOption<T>>;
  size?: 'sm' | 'md';
  className?: string;
  'aria-label'?: string;
}

/**
 * Segmented control built on Radix ToggleGroup (single). A white thumb slides
 * between options; its geometry is measured so labels of any width work.
 */
export function Segmented<T extends string>({
  value,
  onValueChange,
  options,
  size = 'md',
  className,
  'aria-label': ariaLabel,
}: SegmentedProps<T>) {
  const rootRef = React.useRef<HTMLDivElement | null>(null);
  const itemRefs = React.useRef(new Map<string, HTMLButtonElement>());
  const [thumb, setThumb] = React.useState<{ x: number; w: number } | null>(null);
  const [animated, setAnimated] = React.useState(false);

  const measure = React.useCallback(() => {
    const el = itemRefs.current.get(value);
    if (!el) {
      setThumb(null);
      return;
    }
    setThumb((prev) =>
      prev && prev.x === el.offsetLeft && prev.w === el.offsetWidth
        ? prev
        : { x: el.offsetLeft, w: el.offsetWidth },
    );
  }, [value]);

  React.useLayoutEffect(() => {
    measure();
  }, [measure, options]);

  React.useEffect(() => {
    const root = rootRef.current;
    if (!root || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => measure());
    ro.observe(root);
    return () => ro.disconnect();
  }, [measure]);

  // Enable the slide transition only after the first measured paint.
  React.useEffect(() => {
    if (!thumb || animated) return;
    const raf = requestAnimationFrame(() => setAnimated(true));
    return () => cancelAnimationFrame(raf);
  }, [thumb, animated]);

  const h = size === 'sm' ? 'h-7' : 'h-8';

  return (
    <ToggleGroupPrimitive.Root
      ref={rootRef}
      type="single"
      value={value}
      onValueChange={(next) => {
        if (next) onValueChange(next as T);
      }}
      aria-label={ariaLabel}
      className={cn('relative inline-flex shrink-0 items-center rounded-lg bg-zinc-100 p-0.5', h, className)}
    >
      <span
        aria-hidden
        className={cn(
          'pointer-events-none absolute bottom-0.5 left-0 top-0.5 rounded-md bg-white',
          'shadow-[0_1px_2px_rgb(9_9_11/0.08),0_0_0_0.5px_rgb(9_9_11/0.08)]',
          animated && 'transition-[transform,width] duration-300 ease-out-quint',
          !thumb && 'opacity-0',
        )}
        style={thumb ? { width: thumb.w, transform: `translateX(${thumb.x}px)` } : undefined}
      />
      {options.map((opt) => (
        <ToggleGroupPrimitive.Item
          key={opt.value}
          value={opt.value}
          title={opt.title}
          ref={(node) => {
            if (node) itemRefs.current.set(opt.value, node);
            else itemRefs.current.delete(opt.value);
          }}
          className={cn(
            'relative z-10 inline-flex h-full items-center justify-center gap-1.5 rounded-md px-3 text-ui font-medium tabular-nums outline-none',
            'text-zinc-500 transition-colors duration-150 hover:text-zinc-800 data-[state=on]:text-ink',
            'focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-zinc-950/20',
          )}
        >
          {opt.label}
        </ToggleGroupPrimitive.Item>
      ))}
    </ToggleGroupPrimitive.Root>
  );
}

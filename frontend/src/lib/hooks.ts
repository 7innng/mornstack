import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';

/** Wall-clock that ticks while `active` (for live run timers). */
export function useNow(active: boolean, intervalMs = 1000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(timer);
  }, [active, intervalMs]);
  return now;
}

/** A boolean that flips on for `durationMs` each time `trigger` is called. */
export function useTimedFlag(durationMs: number): [boolean, () => void] {
  const [on, setOn] = useState(false);
  const timer = useRef<number | null>(null);
  useEffect(
    () => () => {
      if (timer.current) window.clearTimeout(timer.current);
    },
    [],
  );
  const trigger = useCallback(() => {
    setOn(true);
    if (timer.current) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setOn(false), durationMs);
  }, [durationMs]);
  return [on, trigger];
}

/** Grow a textarea with its content between `minRows` and `maxRows`. */
export function useAutosize(
  ref: RefObject<HTMLTextAreaElement | null>,
  value: string,
  minRows: number,
  maxRows: number,
) {
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const style = window.getComputedStyle(el);
    const line = parseFloat(style.lineHeight) || 22;
    const padding = parseFloat(style.paddingTop) + parseFloat(style.paddingBottom);
    const min = line * minRows + padding;
    const max = line * maxRows + padding;
    el.style.height = 'auto';
    const next = Math.min(max, Math.max(min, el.scrollHeight));
    el.style.height = `${next}px`;
    el.style.overflowY = el.scrollHeight > max ? 'auto' : 'hidden';
  }, [ref, value, minRows, maxRows]);
}

/** True once the element has been scrolled away from the top. */
export function useScrolled(ref: RefObject<HTMLElement | null>, threshold = 2): boolean {
  const [scrolled, setScrolled] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onScroll = () => setScrolled(el.scrollTop > threshold);
    onScroll();
    el.addEventListener('scroll', onScroll, { passive: true });
    return () => el.removeEventListener('scroll', onScroll);
  }, [ref, threshold]);
  return scrolled;
}

/** Scroll an element into view and play the jump highlight. Retries briefly while the target mounts. */
export function revealElement(id: string, attempts = 24) {
  const el = document.getElementById(id);
  if (!el) {
    if (attempts > 0) window.setTimeout(() => revealElement(id, attempts - 1), 60);
    return;
  }
  el.scrollIntoView({ behavior: 'smooth', block: 'center' });
  el.classList.remove('ms-flash');
  void el.offsetWidth;
  el.classList.add('ms-flash');
  window.setTimeout(() => el.classList.remove('ms-flash'), 1900);
}

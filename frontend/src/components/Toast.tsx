import { Check } from 'lucide-react';
import { cn } from '../lib/utils';

export interface ToastState {
  id: number;
  message: string;
  tone: 'info' | 'success' | 'error';
}

/** Bottom-center ink pill; content is kept while it animates out. */
export function Toast({ toast, visible }: { toast: ToastState | null; visible: boolean }) {
  return (
    <div
      role="status"
      aria-live="polite"
      className={cn(
        'pointer-events-none fixed bottom-6 left-1/2 z-[60] -translate-x-1/2',
        'transition-[opacity,translate,scale,filter] duration-300 ease-out-quint',
        visible && toast
          ? 'translate-y-0 scale-100 opacity-100 blur-[0px]'
          : 'translate-y-2 scale-[0.97] opacity-0 blur-[5px]',
      )}
    >
      {toast && (
        <div
          key={toast.id}
          className="flex h-9 items-center gap-2 whitespace-nowrap rounded-full bg-ink pl-3.5 pr-4 text-ui font-medium text-white shadow-[0_10px_30px_-8px_rgb(9_9_11/0.45)] ring-1 ring-white/10 animate-text-blur"
        >
          {toast.tone === 'success' && <Check className="size-3.5 [stroke-width:2.25]" />}
          {toast.tone === 'error' && <span className="size-1.5 rounded-full bg-signal" />}
          {toast.message}
        </div>
      )}
    </div>
  );
}

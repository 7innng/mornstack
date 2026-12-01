import { useMemo, useState } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { cn } from '../../lib/utils';
import { Button } from './button';

interface CalendarProps {
  selected?: string; // YYYY-MM-DD
  today?: string; // YYYY-MM-DD
  tomorrow?: string; // YYYY-MM-DD
  onSelect: (date: string) => void;
}

const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'];

function parseIso(iso?: string): Date {
  if (iso && /^\d{4}-\d{2}-\d{2}$/.test(iso)) {
    const [y, m, d] = iso.split('-').map(Number);
    return new Date(y, m - 1, d);
  }
  return new Date();
}

function toIso(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

export function Calendar({ selected, today, tomorrow, onSelect }: CalendarProps) {
  const initial = parseIso(selected || today);
  const [viewYear, setViewYear] = useState(initial.getFullYear());
  const [viewMonth, setViewMonth] = useState(initial.getMonth()); // 0-11

  const cells = useMemo(() => {
    const firstDay = new Date(viewYear, viewMonth, 1);
    const startOffset = firstDay.getDay();
    const grid: Array<{ day: number; iso: string; inMonth: boolean }> = [];
    for (let i = 0; i < 42; i++) {
      const d = new Date(viewYear, viewMonth, 1 - startOffset + i);
      grid.push({ day: d.getDate(), iso: toIso(d), inMonth: d.getMonth() === viewMonth });
    }
    return grid;
  }, [viewYear, viewMonth]);

  const shiftMonth = (delta: number) => {
    const next = new Date(viewYear, viewMonth + delta, 1);
    setViewYear(next.getFullYear());
    setViewMonth(next.getMonth());
  };

  return (
    <div className="w-[252px] select-none">
      <div className="mb-2 flex items-center justify-between">
        <span
          key={`${viewYear}-${viewMonth}`}
          className="inline-block pl-1.5 text-ui font-semibold tabular-nums text-ink animate-text-blur"
        >
          {viewYear}年{viewMonth + 1}月
        </span>
        <div className="flex items-center">
          <Button variant="ghost" size="icon-xs" onClick={() => shiftMonth(-1)} aria-label="上个月">
            <ChevronLeft />
          </Button>
          <Button variant="ghost" size="icon-xs" onClick={() => shiftMonth(1)} aria-label="下个月">
            <ChevronRight />
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-7 text-center">
        {WEEKDAYS.map((w) => (
          <div key={w} className="py-1 text-meta text-zinc-400">
            {w}
          </div>
        ))}
      </div>

      <div key={`${viewYear}-${viewMonth}`} className="grid grid-cols-7 gap-y-0.5 animate-blur-in">
        {cells.map((cell) => {
          const isSelected = cell.iso === selected;
          const isToday = cell.iso === today;
          return (
            <button
              key={cell.iso}
              type="button"
              onClick={() => onSelect(cell.iso)}
              className={cn(
                'relative mx-auto flex size-8 items-center justify-center rounded-lg text-ui tabular-nums outline-none transition-colors duration-150',
                'focus-visible:outline-2 focus-visible:outline-zinc-950/25',
                isSelected
                  ? 'bg-ink font-semibold text-white'
                  : cell.inMonth
                    ? 'text-zinc-700 hover:bg-zinc-100 hover:text-ink'
                    : 'text-zinc-300 hover:bg-zinc-50 hover:text-zinc-500',
                !isSelected && isToday && 'font-semibold text-ink',
              )}
            >
              {cell.day}
              {isToday && (
                <span
                  className={cn(
                    'absolute bottom-1 size-1 rounded-full',
                    isSelected ? 'bg-white/80' : 'bg-ink',
                  )}
                />
              )}
            </button>
          );
        })}
      </div>

      {(today || tomorrow) && (
        <div className="mt-3 flex items-center gap-2 border-t border-zinc-100 pt-3">
          {today && (
            <Button size="sm" className="flex-1" onClick={() => onSelect(today)}>
              今日
            </Button>
          )}
          {tomorrow && (
            <Button size="sm" className="flex-1" onClick={() => onSelect(tomorrow)}>
              明日
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

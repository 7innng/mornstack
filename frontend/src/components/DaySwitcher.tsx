import { useState } from 'react';
import { Calendar as CalendarIcon } from 'lucide-react';
import { formatMonthDay, formatWeekday } from '../lib/dates';
import { cn } from '../lib/utils';
import type { DateContext } from '../types';
import { Calendar } from './ui/calendar';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface Props {
  dates: DateContext;
  value: string;
  onChange: (date: string) => void;
}

/** 1-click 今日 / 明日 switcher + calendar trigger for any other date. */
export function DaySwitcher({ dates, value, onChange }: Props) {
  const [open, setOpen] = useState(false);
  const isToday = value === dates.today;
  const isTomorrow = value === dates.tomorrow;
  const isOther = !isToday && !isTomorrow;

  return (
    <div className="inline-flex items-center gap-1.5">
      <div
        role="tablist"
        aria-label="日期"
        className="inline-flex h-8 items-center rounded-lg bg-zinc-950/[0.045] p-0.5 text-ui"
      >
        <button
          type="button"
          role="tab"
          aria-selected={isToday}
          onClick={() => onChange(dates.today)}
          className={cn(
            'inline-flex h-7 items-center rounded-[6px] px-2.5 font-medium outline-none transition-all duration-150',
            isToday
              ? 'bg-white text-ink shadow-card ring-1 ring-zinc-950/[0.06]'
              : 'text-zinc-500 hover:text-ink',
          )}
        >
          今日
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={isTomorrow}
          onClick={() => onChange(dates.tomorrow)}
          className={cn(
            'inline-flex h-7 items-center rounded-[6px] px-2.5 font-medium outline-none transition-all duration-150',
            isTomorrow
              ? 'bg-white text-ink shadow-card ring-1 ring-zinc-950/[0.06]'
              : 'text-zinc-500 hover:text-ink',
          )}
        >
          明日
        </button>
      </div>

      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          title="选择其他日期"
          aria-label="选择其他日期"
          className={cn(
            'inline-flex h-8 items-center gap-1.5 rounded-lg px-2 text-ui outline-none transition-colors duration-150',
            'hover:bg-zinc-950/[0.04] data-[state=open]:bg-zinc-950/[0.06]',
            'focus-visible:outline-2 focus-visible:outline-zinc-950/20',
            isOther ? 'bg-zinc-950/[0.05] font-medium text-ink' : 'text-zinc-400 hover:text-ink',
          )}
        >
          <CalendarIcon className="size-3.5 shrink-0" />
          <span key={value} className="inline-block animate-text-blur tabular-nums">
            {formatMonthDay(value)} {formatWeekday(value)}
          </span>
        </PopoverTrigger>
        <PopoverContent align="start" sideOffset={8} className="w-auto p-3">
          <Calendar
            selected={value}
            today={dates.today}
            tomorrow={dates.tomorrow}
            onSelect={(d) => {
              onChange(d);
              setOpen(false);
            }}
          />
        </PopoverContent>
      </Popover>
    </div>
  );
}

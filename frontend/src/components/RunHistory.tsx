import { useState } from 'react';
import { History } from 'lucide-react';
import { api } from '../lib/api';
import { dayTitle, formatClock, formatElapsed } from '../lib/dates';
import { formatTokens } from '../lib/errors';
import { triggerLabel } from '../lib/plan';
import { cn } from '../lib/utils';
import type { DateContext, PlanRun, RunState } from '../types';
import { buttonVariants } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Spinner } from './ui/spinner';

const STATE_LABEL: Record<RunState, string> = {
  queued: '排队',
  running: '进行中',
  succeeded: '完成',
  failed: '失败',
  canceled: '取消',
  superseded: '作废',
};

function StateDot({ state }: { state: RunState }) {
  if (state === 'running' || state === 'queued') return <Spinner className="size-3 text-zinc-500" />;
  return (
    <span
      className={cn(
        'size-1.5 rounded-full',
        state === 'succeeded' ? 'bg-ink' : state === 'failed' ? 'bg-signal' : 'bg-zinc-300',
      )}
    />
  );
}

interface Props {
  projectId: string;
  dates: DateContext;
  className?: string;
}

/** Recent planning runs for one project, fetched when opened. */
export function RunHistory({ projectId, dates, className }: Props) {
  const [open, setOpen] = useState(false);
  const [runs, setRuns] = useState<PlanRun[] | null>(null);

  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (next) {
      void api
        .listRecentRuns(projectId)
        .then(setRuns)
        .catch(() => setRuns([]));
    }
  };

  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger
        className={buttonVariants({ variant: 'ghost', size: 'icon-sm', className })}
        title="运行记录"
        aria-label="运行记录"
      >
        <History />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[300px] p-1.5">
        <div className="px-2 pb-1.5 pt-1 text-meta text-zinc-400">运行记录</div>
        {runs === null ? (
          <div className="flex h-16 items-center justify-center">
            <Spinner className="text-zinc-400" />
          </div>
        ) : runs.length === 0 ? (
          <p className="px-2 pb-3 pt-1 text-ui text-zinc-400">暂无记录</p>
        ) : (
          <ul className="max-h-[300px] overflow-y-auto">
            {runs.slice(0, 12).map((run) => (
              <li key={run.id} className="flex h-9 items-center gap-2.5 rounded-lg px-2 text-ui hover:bg-zinc-50">
                <span className="flex w-3 justify-center">
                  <StateDot state={run.state} />
                </span>
                <span className="w-8 shrink-0 text-zinc-800">{triggerLabel(run.trigger)}</span>
                <span className="min-w-0 flex-1 truncate tabular-nums text-zinc-500">
                  {dayTitle(run.targetDate, dates)}
                  <span className="ml-1.5 text-zinc-400">{formatClock(run.startedAt || run.createdAt)}</span>
                </span>
                <span className="shrink-0 text-meta tabular-nums text-zinc-400">
                  {run.state === 'succeeded' || run.state === 'failed'
                    ? `${formatElapsed(run.elapsedMs)}${run.usage?.outputTokens ? `  ${formatTokens(run.usage.inputTokens + run.usage.outputTokens)}` : ''}`
                    : STATE_LABEL[run.state]}
                </span>
              </li>
            ))}
          </ul>
        )}
      </PopoverContent>
    </Popover>
  );
}

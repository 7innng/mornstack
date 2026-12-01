import { useState } from 'react';
import { Layers, Play, Square, X } from 'lucide-react';
import { dayTitle, formatElapsed } from '../lib/dates';
import { formatStageLabel } from '../lib/errors';
import { useNow } from '../lib/hooks';
import { cn } from '../lib/utils';
import type { DateContext, QueueItem, QueueSnapshot } from '../types';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Spinner } from './ui/spinner';

interface Props {
  queue: QueueSnapshot;
  dates: DateContext;
  onRefresh: () => void;
  onRunNow: (itemId: string) => Promise<void>;
  onCancel: (itemId: string) => Promise<void>;
}

function kindLabel(item: QueueItem): string {
  switch (item.kind) {
    case 'profile':
      return '画像';
    case 'route':
      return '归类';
    case 'task_qa':
      return '问答';
    case 'today_delay':
      return '今日自动';
    case 'plan':
      if (item.trigger === 'nightly') return '夜间';
      if (item.trigger === 'auto_today') return '今日自动';
      return '规划';
  }
}

function activeStageText(item: QueueItem): string {
  if (item.kind === 'route') return '匹配项目中';
  if (item.kind === 'profile') {
    return item.stage && item.stage !== 'profiling' ? formatStageLabel(item.stage) : '分析项目中';
  }
  if (item.kind === 'task_qa') {
    return item.stage ? formatStageLabel(item.stage) : '分析任务中';
  }
  return formatStageLabel(item.stage || 'planning');
}

function activeTriggerLabel(item: QueueItem): string {
  if (item.kind === 'profile') return '分析画像';
  if (item.kind === 'route') return '归类中';
  if (item.kind === 'task_qa') return '任务问答';
  return '规划中';
}

/** Header trigger + live background queue inspector with run-now and cancel controls. */
export function QueuePopover({ queue, dates, onRefresh, onRunNow, onCancel }: Props) {
  const [open, setOpen] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);

  const active = queue.active;
  const items = queue.items;
  const blockedCount = items.filter((i) => i.state === 'blocked').length;
  const hasWaitingTimer = items.some((i) => i.state === 'waiting');
  const needsTick = open && (Boolean(active) || hasWaitingTimer);
  const now = useNow(needsTick);

  const totalCount = (active ? 1 : 0) + items.length;

  const triggerStatusKey = active
    ? `active:${active.kind}`
    : blockedCount > 0
      ? `blocked:${blockedCount}`
      : items.length > 0
        ? `queued:${items.length}`
        : 'idle';

  const handleRun = async (itemId: string) => {
    setBusyId(itemId);
    try {
      await onRunNow(itemId);
    } finally {
      setBusyId(null);
    }
  };

  const handleCancel = async (itemId: string) => {
    setBusyId(itemId);
    try {
      await onCancel(itemId);
    } finally {
      setBusyId(null);
    }
  };

  const activeElapsedMs = active?.startedAt ? Math.max(0, now - new Date(active.startedAt).getTime()) : 0;

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) onRefresh();
      }}
    >
      <PopoverTrigger
        aria-label="后台队列"
        title="后台队列"
        className={cn(
          'inline-flex h-8 items-center gap-1.5 rounded-lg text-ui outline-none transition-colors duration-150',
          'hover:bg-zinc-950/[0.04] data-[state=open]:bg-zinc-950/[0.06]',
          'focus-visible:outline-2 focus-visible:outline-zinc-950/20',
          totalCount > 0 ? 'px-2.5 text-zinc-700' : 'w-8 justify-center text-zinc-400 hover:text-ink',
        )}
      >
        {active ? (
          <>
            <Spinner className="size-3.5 text-zinc-500" />
            <span key={triggerStatusKey} className="inline-block animate-text-blur font-medium text-ink">
              {activeTriggerLabel(active)}
            </span>
            {items.length > 0 && <span className="text-meta tabular-nums text-zinc-400">+{items.length}</span>}
          </>
        ) : blockedCount > 0 ? (
          <>
            <span className="size-1.5 rounded-full bg-signal" />
            <span key={triggerStatusKey} className="inline-block animate-text-blur font-medium text-ink">
              待授权
            </span>
            <span className="text-meta tabular-nums text-zinc-400">{items.length}</span>
          </>
        ) : items.length > 0 ? (
          <>
            <span className="size-1.5 rounded-full bg-zinc-400" />
            <span key={triggerStatusKey} className="inline-block animate-text-blur">
              队列
            </span>
            <span className="text-meta tabular-nums text-zinc-400">{items.length}</span>
          </>
        ) : (
          <Layers className="size-4" />
        )}
      </PopoverTrigger>

      <PopoverContent align="end" sideOffset={8} className="w-[348px] p-2">
        <div className="flex items-center justify-between px-2 pb-1.5 pt-0.5">
          <span className="text-meta font-medium text-zinc-500">后台队列</span>
          <span
            key={active ? 'running' : blockedCount > 0 ? 'blocked' : items.length > 0 ? 'waiting' : 'idle'}
            className="inline-block animate-text-blur text-meta tabular-nums text-zinc-400"
          >
            {active
              ? `执行中${items.length > 0 ? ` · 排队 ${items.length}` : ''}`
              : blockedCount > 0
                ? `${blockedCount} 项待授权`
                : items.length > 0
                  ? `${items.length} 项待执行`
                  : '空闲'}
          </span>
        </div>

        {!active && items.length === 0 ? (
          <p className="px-2 py-5 text-center text-ui text-zinc-400">当前没有后台任务</p>
        ) : (
          <div className="max-h-[340px] space-y-2 overflow-y-auto px-0.5 pb-0.5">
            {active && (
              <div className="rounded-xl border border-hairline bg-canvas p-3">
                <div className="flex items-center gap-2">
                  <Spinner className="size-3.5 text-ink" />
                  <span className="rounded border border-hairline bg-white px-1.5 py-px text-meta text-zinc-600">
                    {kindLabel(active)}
                  </span>
                  <span className="min-w-0 flex-1 truncate text-ui font-medium text-ink">{active.title}</span>
                  {active.canCancel && (
                    <Button
                      size="xs"
                      variant="ghost"
                      disabled={busyId === active.id}
                      onClick={() => void handleCancel(active.id)}
                      className="text-zinc-500 hover:text-ink"
                    >
                      <Square className="size-2.5! fill-current" />
                      停止
                    </Button>
                  )}
                </div>
                <div className="mt-1.5 flex items-center gap-2 pl-5.5 text-meta text-zinc-500">
                  <span key={active.stage || active.kind} className="inline-block animate-text-blur">
                    {activeStageText(active)}
                  </span>
                  {active.targetDate && <span>· {dayTitle(active.targetDate, dates)}</span>}
                  {active.stepCount ? (
                    <span className="tabular-nums text-zinc-400">· {active.stepCount} 步</span>
                  ) : null}
                  <span className="ml-auto tabular-nums text-zinc-400">{formatElapsed(activeElapsedMs)}</span>
                </div>
                {active.detail && (
                  <p
                    title={active.detail}
                    className="mt-1 truncate pl-5.5 text-[11.5px] text-zinc-500"
                  >
                    {active.detail}
                  </p>
                )}
              </div>
            )}

            {items.length > 0 && (
              <ul className="divide-y divide-zinc-100 rounded-xl border border-hairline bg-white">
                {items.map((item) => {
                  const isBusy = busyId === item.id;
                  const waitSec =
                    item.state === 'waiting' && item.dueAt
                      ? Math.max(0, Math.ceil((new Date(item.dueAt).getTime() - now) / 1000))
                      : null;

                  const subText =
                    item.state === 'blocked'
                      ? '需要数据授权'
                      : item.state === 'waiting'
                        ? waitSec && waitSec > 0
                          ? `约 ${waitSec}s 后自动执行`
                          : '即将执行'
                        : item.prioritized
                          ? '已置顶 · 下一个执行'
                          : active
                            ? '排队等待中'
                            : '待执行';

                  const runLabel =
                    item.state === 'blocked'
                      ? '授权执行'
                      : item.state === 'waiting' || !active
                        ? '立即执行'
                        : '优先';

                  return (
                    <li
                      key={item.id}
                      className="flex items-center gap-2.5 px-3 py-2.5"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="shrink-0 rounded border border-hairline bg-canvas px-1.5 py-px text-meta text-zinc-500">
                            {kindLabel(item)}
                          </span>
                          <span className="min-w-0 truncate text-ui font-medium text-ink">{item.title}</span>
                          {item.targetDate && (
                            <span className="shrink-0 text-meta text-zinc-400">{dayTitle(item.targetDate, dates)}</span>
                          )}
                        </div>
                        <div className="mt-0.5 flex items-center gap-1.5 text-meta text-zinc-500">
                          {item.state === 'blocked' && <span className="size-1.5 rounded-full bg-signal" />}
                          {item.prioritized && <span className="size-1.5 rounded-full bg-ink" />}
                          <span>{subText}</span>
                        </div>
                      </div>

                      <div className="flex shrink-0 items-center gap-1">
                        {item.canRunNow && (
                          <Button
                            size="xs"
                            variant={item.state === 'blocked' ? 'primary' : 'secondary'}
                            disabled={isBusy}
                            onClick={() => void handleRun(item.id)}
                          >
                            {isBusy ? <Spinner className="size-3" /> : <Play className="size-2.5! fill-current" />}
                            {runLabel}
                          </Button>
                        )}
                        {item.canCancel && (
                          <Button
                            size="icon-xs"
                            variant="ghost"
                            disabled={isBusy}
                            onClick={() => void handleCancel(item.id)}
                            aria-label="移除"
                            title="移除"
                            className="text-zinc-400 hover:text-ink"
                          >
                            <X />
                          </Button>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}

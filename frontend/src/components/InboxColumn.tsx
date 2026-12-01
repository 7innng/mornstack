import { forwardRef, useImperativeHandle, useMemo, useRef, useState, type DragEvent } from 'react';
import { ImagePlus, Moon, Settings2, Sparkles } from 'lucide-react';
import { dayTitle } from '../lib/dates';
import { buildTodoPlanIndex, deriveBatchView, isBatchStale, type TaskRef } from '../lib/plan';
import { cn } from '../lib/utils';
import type {
  Batch,
  DateContext,
  MentionTaskOption,
  PendingImageDraft,
  PlanRun,
  Project,
  Settings,
  TodoItem,
} from '../types';
import { Composer, type ComposerHandle, type ComposerQAStatus } from './Composer';
import { EmptyState } from './EmptyState';
import { MaterialItem, type MaterialHandlers } from './MaterialItem';
import { NeedsConfirmBanner } from './NeedsConfirmBanner';
import { Button } from './ui/button';
import { Kbd } from './ui/kbd';
import { Spinner } from './ui/spinner';

export interface InboxColumnHandle {
  focusComposer: (prefill?: string) => void;
}

interface Props {
  dates: DateContext;
  date: string;
  scopeId: string | null;
  todos: TodoItem[];
  batches: Batch[];
  projects: Project[];
  settings: Settings | null;
  needsConfirm: TodoItem[];
  activeRuns: Record<string, PlanRun>;
  freshTodoIds: ReadonlySet<string>;
  captureDisabled: boolean;
  mentionTasks: MentionTaskOption[];
  completedTaskNumbers: ReadonlySet<number>;
  selectedTasks: MentionTaskOption[];
  onSelectedTasksChange: (next: MentionTaskOption[]) => void;
  askingTask: boolean;
  qaStatus?: ComposerQAStatus | null;
  onCancelQA?: (itemId: string) => void;
  onCapture: (payload: { text: string; drafts: PendingImageDraft[] }) => Promise<boolean>;
  onAskTasks: (payload: {
    projectId: string;
    taskIds: string[];
    question: string;
    drafts: PendingImageDraft[];
  }) => Promise<boolean>;
  onAdjustTasks: (payload: {
    projectId: string;
    taskIds: string[];
    text: string;
    drafts: PendingImageDraft[];
  }) => Promise<boolean>;
  onRunPlans: (projectIds: string[], date: string) => void;
  onOpenSettings: () => void;
  onNewProject: () => void;
  onJumpToTask: (ref: TaskRef) => void;
  onPreviewImage: (src: string, caption?: string) => void;
  onWarning: (message: string) => void;
  materialHandlers: Omit<MaterialHandlers, 'onJumpToTask' | 'onWarning' | 'onPreviewImage'>;
}

/** Right column: materials for the currently viewed date, synced with the left plan stack. */
export const InboxColumn = forwardRef<InboxColumnHandle, Props>(function InboxColumn(
  {
    dates,
    date,
    scopeId,
    todos,
    batches,
    projects,
    settings,
    needsConfirm,
    activeRuns,
    freshTodoIds,
    captureDisabled,
    mentionTasks,
    completedTaskNumbers,
    selectedTasks,
    onSelectedTasksChange,
    askingTask,
    qaStatus,
    onCancelQA,
    onCapture,
    onAskTasks,
    onAdjustTasks,
    onRunPlans,
    onOpenSettings,
    onNewProject,
    onJumpToTask,
    onPreviewImage,
    onWarning,
    materialHandlers,
  },
  ref,
) {
  const composerRef = useRef<ComposerHandle | null>(null);
  const dragDepth = useRef(0);
  const [dragging, setDragging] = useState(false);

  useImperativeHandle(
    ref,
    () => ({
      focusComposer: (prefill?: string) => {
        if (prefill !== undefined) {
          composerRef.current?.prefillText(prefill);
        } else {
          composerRef.current?.focus();
        }
      },
    }),
    [],
  );

  const taskRefById = useMemo(() => {
    const map = new Map<string, TaskRef>();
    for (const batch of batches) {
      const view = deriveBatchView(batch);
      for (const task of view.tasks) {
        map.set(task.id, {
          projectId: batch.projectId,
          date: batch.targetDate,
          taskId: task.id,
          number: view.numberById.get(task.id) ?? 1,
          done: task.done,
        });
      }
    }
    return map;
  }, [batches]);

  const scopedProject = scopeId ? projects.find((p) => p.id === scopeId) : undefined;
  const visibleTodos = useMemo(() => {
    const filtered = scopeId ? todos.filter((t) => t.projectId === scopeId || !t.projectId) : todos;
    return [...filtered].sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  }, [scopeId, todos]);

  const planIndex = useMemo(() => buildTodoPlanIndex(batches), [batches]);

  const status = useMemo(() => {
    const scopedBatches = scopeId ? batches.filter((b) => b.projectId === scopeId) : batches;
    const running = Object.values(activeRuns).some(
      (r) => r.targetDate === date && (!scopeId || r.projectId === scopeId),
    );
    const batchByProject = new Map(scopedBatches.map((b) => [b.projectId, b]));
    const projectIds = new Set(projects.map((p) => p.id));
    const withMaterials = [
      ...new Set(
        visibleTodos
          .map((t) => t.projectId)
          .filter((id) => id && projectIds.has(id) && (!scopeId || id === scopeId)),
      ),
    ];
    const pending = withMaterials.filter((pid) => {
      const b = batchByProject.get(pid);
      return !b || isBatchStale(b);
    });
    const staleCount = withMaterials.filter((pid) => {
      const b = batchByProject.get(pid);
      return Boolean(b && isBatchStale(b));
    }).length;
    const taskCount = scopedBatches.reduce((n, b) => n + deriveBatchView(b).total, 0);
    return {
      running,
      pending,
      staleCount,
      taskCount,
      hasPlan: scopedBatches.length > 0,
    };
  }, [activeRuns, batches, date, projects, scopeId, visibleTodos]);

  const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer.types).includes('Files');
  const dateLabel = dayTitle(date, dates);
  const isTomorrow = date === dates.tomorrow;
  const isToday = date === dates.today;

  const footerKey = status.running
    ? 'running'
    : status.pending.length > 0
      ? `pending:${status.staleCount > 0 ? 'stale' : 'new'}`
      : status.hasPlan
        ? `ready:${date}:${status.taskCount}`
        : isTomorrow && settings?.nightlyEnabled
          ? `nightly:${settings.nightlyTime}`
          : isToday && settings?.autoPlanTodayEnabled
            ? 'auto_today'
            : isTomorrow
              ? 'nightly_off'
              : 'idle';

  return (
    <aside
      className="relative flex h-full w-[clamp(340px,30vw,420px)] shrink-0 flex-col border-l border-hairline bg-white"
      onDragEnter={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        dragDepth.current += 1;
        setDragging(true);
      }}
      onDragOver={(e) => {
        if (hasFiles(e)) e.preventDefault();
      }}
      onDragLeave={() => {
        dragDepth.current = Math.max(0, dragDepth.current - 1);
        if (dragDepth.current === 0) setDragging(false);
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        dragDepth.current = 0;
        setDragging(false);
        composerRef.current?.addFiles(Array.from(e.dataTransfer.files));
        composerRef.current?.focus();
      }}
    >
      <header className="wails-drag flex h-[54px] shrink-0 items-center gap-2 pl-5 pr-3">
        <h2 className="font-display text-title font-bold text-ink">素材</h2>
        <span
          key={date}
          className="inline-flex animate-text-blur items-center rounded-md bg-zinc-100 px-2 py-0.5 text-meta font-medium text-zinc-600"
        >
          {dateLabel}
        </span>
        <div className="wails-no-drag ml-auto flex items-center gap-1">
          {visibleTodos.length > 0 && (
            <span
              key={`${date}:${scopeId ?? ''}:${visibleTodos.length}`}
              className="mr-1.5 inline-block animate-text-blur text-meta font-medium tabular-nums text-zinc-500"
            >
              {visibleTodos.length} 条
            </span>
          )}
          <Button variant="ghost" size="icon-sm" onClick={onOpenSettings} title="设置 ⌘," aria-label="设置">
            <Settings2 className="size-4!" />
          </Button>
        </div>
      </header>

      <div className="shrink-0 px-4 pb-4">
        <Composer
          ref={composerRef}
          captureDisabled={captureDisabled}
          targetDateLabel={dateLabel}
          scopedProjectName={scopedProject?.name}
          mentionTasks={mentionTasks}
          completedNumbers={completedTaskNumbers}
          selectedTasks={selectedTasks}
          onSelectedTasksChange={onSelectedTasksChange}
          askingTask={askingTask}
          qaStatus={qaStatus}
          onCancelQA={onCancelQA}
          onSubmit={onCapture}
          onAskTasks={onAskTasks}
          onAdjustTasks={onAdjustTasks}
          onWarning={onWarning}
        />
      </div>

      <NeedsConfirmBanner
        items={needsConfirm}
        projects={projects}
        dates={dates}
        onAssign={(todoId, projectId) => materialHandlers.onAssign(todoId, projectId)}
        onNewProject={onNewProject}
      />

      <div className="scroll-pane min-h-0 flex-1 border-t border-zinc-100">
        <div
          key={`${date}|${scopeId ?? ''}|${visibleTodos.length === 0 ? 'empty' : 'list'}`}
          className={cn('animate-blur-in', visibleTodos.length === 0 && 'h-full')}
        >
          {visibleTodos.length === 0 ? (
            <EmptyState
              className="h-full justify-center px-8 pb-16"
              title={`${dateLabel}还没有素材`}
              hint={
                <span className="inline-flex items-center gap-1">
                  在任意应用按
                  <span className="mx-0.5 inline-flex gap-0.5">
                    <Kbd>⌘</Kbd>
                    <Kbd>⇧</Kbd>
                    <Kbd>M</Kbd>
                  </span>
                  快速收集
                </span>
              }
            />
          ) : (
            <ul className="divide-y divide-zinc-100 pb-6">
              {visibleTodos.map((todo) => (
                <MaterialItem
                  key={todo.id}
                  todo={todo}
                  domId={`inbox-todo-${todo.id}`}
                  projects={projects}
                  dates={dates}
                  plan={planIndex.get(todo.id)}
                  taskRefById={taskRefById}
                  fresh={freshTodoIds.has(todo.id)}
                  onJumpToTask={onJumpToTask}
                  onPreviewImage={onPreviewImage}
                  onWarning={onWarning}
                  {...materialHandlers}
                />
              ))}
            </ul>
          )}
        </div>
      </div>

      <footer className="flex h-12 shrink-0 items-center border-t border-hairline bg-subtle/50 pl-5 pr-3 text-ui">
        <div key={footerKey} className="flex w-full items-center gap-2 animate-text-blur">
          {status.running ? (
            <>
              <Spinner className="text-zinc-500" />
              <span className="font-medium text-zinc-700">正在生成计划</span>
            </>
          ) : status.pending.length > 0 ? (
            <>
              <span className="size-2 rounded-full bg-sky-500" />
              <span className="font-medium text-zinc-700">
                {status.staleCount > 0 ? '素材已更新' : '素材待规划'}
              </span>
              <Button
                variant="primary"
                size="sm"
                className="ml-auto"
                onClick={() => onRunPlans(status.pending, date)}
              >
                {status.staleCount > 0 ? '更新计划' : '生成计划'}
              </Button>
            </>
          ) : status.hasPlan ? (
            <>
              <span className="size-2 rounded-full bg-emerald-500" />
              <span className="font-medium text-zinc-700">{dateLabel}计划已就绪</span>
              <span className="tabular-nums text-zinc-500">{status.taskCount} 项</span>
            </>
          ) : isTomorrow && settings?.nightlyEnabled ? (
            <>
              <Moon className="size-3.5 text-zinc-400" />
              <span className="tabular-nums text-zinc-600">每晚 {settings.nightlyTime} 自动规划明日</span>
            </>
          ) : isToday && settings?.autoPlanTodayEnabled ? (
            <>
              <Sparkles className="size-3.5 text-zinc-400" />
              <span className="text-zinc-500">今日自动规划已开启</span>
            </>
          ) : isTomorrow ? (
            <>
              <Moon className="size-3.5 text-zinc-300" />
              <span className="text-zinc-400">夜间规划未开启</span>
              <Button variant="ghost" size="sm" className="ml-auto" onClick={onOpenSettings}>
                设置
              </Button>
            </>
          ) : (
            <span className="text-zinc-400">收集素材后即可生成计划</span>
          )}
        </div>
      </footer>

      <div
        aria-hidden={!dragging}
        className={cn(
          'pointer-events-none absolute inset-0 z-20 bg-white/90 p-2 transition-opacity duration-200 ease-out-quint',
          dragging ? 'opacity-100' : 'opacity-0',
        )}
      >
        <div
          className={cn(
            'flex h-full flex-col items-center justify-center gap-2 rounded-2xl border-[1.5px] border-dashed border-zinc-300 transition-transform duration-200 ease-out-quint',
            dragging ? 'scale-100' : 'scale-[0.98]',
          )}
        >
          <ImagePlus className="size-5 text-zinc-500" />
          <span className="text-ui font-medium text-zinc-700">松开以添加截图</span>
        </div>
      </div>
    </aside>
  );
});

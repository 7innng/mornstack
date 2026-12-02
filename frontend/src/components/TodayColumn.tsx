import { useMemo, useRef } from 'react';
import { Plus } from 'lucide-react';
import { dayTitle } from '../lib/dates';
import type { ErrorAction } from '../lib/errors';
import { useScrolled } from '../lib/hooks';
import { buildImageIndex, isBatchStale, type TaskRef } from '../lib/plan';
import { cn } from '../lib/utils';
import type {
  BackendError,
  Batch,
  DateContext,
  PlanRun,
  ProgressEvent,
  Project,
  ProjectProfile,
  QueueSnapshot,
  TodoItem,
} from '../types';
import { DaySwitcher } from './DaySwitcher';
import { EmptyState } from './EmptyState';
import { PlanSection, type ClarifyPayload, type CompletedTaskSignal } from './PlanSection';
import { ProgressRing } from './ProgressRing';
import { ProjectSwitcher } from './ProjectSwitcher';
import { QueuePopover } from './QueuePopover';
import { Button } from './ui/button';

interface Props {
  dates: DateContext;
  focusDate: string;
  /** Date the loaded data belongs to (lags `focusDate` briefly while switching). */
  dataDate: string;
  onFocusDateChange: (date: string) => void;
  scopeId: string | null;
  onScopeChange: (projectId: string | null) => void;
  projects: Project[];
  profiles: Record<string, ProjectProfile>;
  todos: TodoItem[];
  batches: Batch[];
  activeRuns: Record<string, PlanRun>;
  progressByKey: Record<string, ProgressEvent>;
  errorByKey: Record<string, BackendError>;
  completedSignalByKey?: Record<string, CompletedTaskSignal>;
  savingTaskIds?: ReadonlySet<string>;
  freshRunIds: ReadonlySet<string>;
  queue: QueueSnapshot;
  onRefreshQueue: () => void;
  onRunQueueItemNow: (itemId: string) => Promise<void>;
  onCancelQueueItem: (itemId: string) => Promise<void>;
  needsConfirmCount: number;
  onRunPlans: (projectIds: string[], date: string, includeCarried?: boolean) => void;
  onCancelRun: (runId: string) => void;
  onDismissError: (key: string) => void;
  onErrorAction: (action: ErrorAction, projectId: string, date: string) => void;
  onToggleTaskDone: (taskId: string, done: boolean) => void;
  onDeferTask: (taskId: string, target: 'today' | 'tomorrow') => void;
  onDeleteTask: (taskId: string) => Promise<boolean>;
  onTargetTask: (taskId: string, prefill?: string) => void;
  onClarifyQuestion: (payload: ClarifyPayload) => Promise<boolean>;
  onDismissQuestion: (questionId: string) => Promise<boolean>;
  onJumpToTask: (ref: TaskRef) => void;
  onJumpToTodo: (todoId: string) => void;
  onPreviewImage: (src: string, caption?: string) => void;
  onWarning: (message: string) => void;
  onNewProject: () => void;
  onEditProject: (project: Project) => void;
  onOpenProfile: (project: Project) => void;
  onDeleteProject: (project: Project) => void;
}

const runKey = (projectId: string, date: string) => `${projectId}::${date}`;
const isMac = typeof navigator !== 'undefined' && /mac/i.test(navigator.platform || navigator.userAgent);

/** Left column: the plan stack for the focused day, grouped by project. */
export function TodayColumn(props: Props) {
  const {
    dates,
    focusDate,
    dataDate,
    onFocusDateChange,
    scopeId,
    projects,
    todos,
    batches,
    activeRuns,
    progressByKey,
    errorByKey,
    completedSignalByKey,
    savingTaskIds,
    freshRunIds,
    onRunPlans,
  } = props;

  const scrollRef = useRef<HTMLDivElement | null>(null);
  const scrolled = useScrolled(scrollRef);
  const date = dataDate;

  const todoById = useMemo(() => new Map(todos.map((t) => [t.id, t])), [todos]);
  const imageById = useMemo(() => buildImageIndex(todos, batches), [todos, batches]);

  const sections = useMemo(() => {
    const batchByProject = new Map(batches.map((b) => [b.projectId, b]));
    const countsByProject = new Map<string, number>();
    for (const t of todos) {
      if (!t.projectId) continue;
      countsByProject.set(t.projectId, (countsByProject.get(t.projectId) ?? 0) + 1);
    }
    const scoped = scopeId ? projects.filter((p) => p.id === scopeId) : projects;
    return scoped
      .map((p) => {
        const key = runKey(p.id, date);
        return {
          project: p,
          batch: batchByProject.get(p.id) ?? null,
          materialCount: countsByProject.get(p.id) ?? 0,
          run: activeRuns[key] ?? null,
          progress: progressByKey[key] ?? null,
          error: errorByKey[key] ?? null,
          completedSignal: completedSignalByKey?.[key] ?? null,
        };
      })
      .filter((s) => scopeId || s.batch || s.run || s.error || s.materialCount > 0);
  }, [batches, todos, scopeId, projects, date, activeRuns, progressByKey, errorByKey, completedSignalByKey]);

  const stats = useMemo(() => {
    let done = 0;
    let total = 0;
    for (const s of sections) {
      if (!s.batch) continue;
      for (const task of s.batch.plan.tasks ?? []) {
        total++;
        if (task.done) done++;
      }
    }
    return { done, total };
  }, [sections]);

  const pendingIds = sections
    .filter((s) => !s.run && s.materialCount > 0 && (!s.batch || isBatchStale(s.batch)))
    .map((s) => s.project.id);
  const anyRunning = sections.some((s) => s.run);
  const runningProjectIds = useMemo(() => {
    const ids = new Set<string>();
    for (const run of Object.values(activeRuns)) ids.add(run.projectId);
    return ids;
  }, [activeRuns]);

  const unassignedCount = todos.filter((t) => !t.projectId).length;
  const loading = dataDate !== focusDate;

  const taskHandlers = {
    onToggleDone: props.onToggleTaskDone,
    onDefer: props.onDeferTask,
    onDelete: props.onDeleteTask,
    onTargetTask: props.onTargetTask,
    onPreviewImage: props.onPreviewImage,
    onWarning: props.onWarning,
  };

  return (
    <section className="relative flex h-full min-w-0 flex-1 flex-col bg-canvas">
      <header
        className={cn(
          'wails-drag relative z-10 flex h-[54px] shrink-0 items-center gap-3 border-b pr-6 transition-colors duration-200',
          isMac ? 'pl-[84px]' : 'pl-6',
          scrolled ? 'border-hairline bg-canvas/95' : 'border-transparent',
        )}
      >
        <div className="wails-no-drag flex min-w-0 items-center">
          <ProjectSwitcher
            projects={projects}
            profiles={props.profiles}
            runningProjectIds={runningProjectIds}
            scopeId={scopeId}
            needsConfirmCount={props.needsConfirmCount}
            onScopeChange={props.onScopeChange}
            onNewProject={props.onNewProject}
            onEditProject={props.onEditProject}
            onOpenProfile={props.onOpenProfile}
            onDeleteProject={props.onDeleteProject}
          />
          <svg viewBox="0 0 16 16" aria-hidden className="mx-1 size-4 shrink-0 text-zinc-300">
            <path d="M10.5 2.5 5.5 13.5" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" />
          </svg>
          <DaySwitcher dates={dates} value={focusDate} onChange={onFocusDateChange} />
        </div>

        <div className="wails-no-drag ml-auto flex shrink-0 items-center gap-2">
          {stats.total > 0 && (
            <span
              key={`${date}:${scopeId ?? ''}`}
              className="inline-flex items-center gap-2 text-ui tabular-nums text-zinc-400 animate-text-blur"
              title="完成进度"
            >
              <ProgressRing value={stats.done} total={stats.total} size={16} />
              <span>
                <span className="font-medium text-ink">{stats.done}</span>/{stats.total}
              </span>
            </span>
          )}
          <QueuePopover
            queue={props.queue}
            dates={dates}
            onRefresh={props.onRefreshQueue}
            onRunNow={props.onRunQueueItemNow}
            onCancel={props.onCancelQueueItem}
          />
          {!anyRunning && pendingIds.length > 1 && (
            <Button size="sm" variant="primary" onClick={() => onRunPlans(pendingIds, date)}>
              全部规划
              <span className="tabular-nums text-white/60">{pendingIds.length}</span>
            </Button>
          )}
        </div>
      </header>

      <div ref={scrollRef} className="scroll-pane min-h-0 flex-1">
        <div
          key={`${date}|${scopeId ?? ''}|${projects.length === 0 ? 'noproj' : sections.length === 0 ? 'empty' : 'list'}`}
          className={cn(
            'mx-auto w-full max-w-[820px] px-8 pb-28 pt-5 transition-opacity duration-200',
            'animate-blur-in',
            loading && 'opacity-50',
          )}
        >
          {projects.length === 0 ? (
            <EmptyState
              className="min-h-[calc(100vh-260px)] justify-center"
              title="添加第一个项目"
              hint="Mornstack 会阅读项目，把素材整理成可执行的计划"
              action={
                <Button variant="primary" size="lg" onClick={props.onNewProject}>
                  <Plus />
                  添加项目
                </Button>
              }
            />
          ) : sections.length === 0 ? (
            <EmptyState
              className="min-h-[calc(100vh-260px)] justify-center"
              title={`${dayTitle(date, dates)}暂无计划`}
              hint={
                unassignedCount > 0
                  ? '右侧有素材待选择项目，归属后即可生成计划'
                  : '在右侧收集素材，完成后即可生成可执行计划'
              }
            />
          ) : (
            <div className="space-y-10">
              {sections.map((s) => (
                <PlanSection
                  key={s.project.id}
                  projectId={s.project.id}
                  name={s.project.name}
                  prMode={Boolean(s.project.prMode)}
                  dates={dates}
                  date={date}
                  batch={s.batch}
                  materialCount={s.materialCount}
                  todoById={todoById}
                  imageById={imageById}
                  run={s.run}
                  progress={s.progress}
                  error={s.error}
                  completedSignal={s.completedSignal}
                  savingTaskIds={savingTaskIds}
                  fresh={Boolean(s.batch && freshRunIds.has(s.batch.runId))}
                  onRunPlan={(pid) => onRunPlans([pid], date)}
                  onReplanWithCarried={(pid) => onRunPlans([pid], date, true)}
                  onCancelRun={props.onCancelRun}
                  onDismissError={(pid) => props.onDismissError(runKey(pid, date))}
                  onErrorAction={(action, pid) => props.onErrorAction(action, pid, date)}
                  onClarifyQuestion={props.onClarifyQuestion}
                  onDismissQuestion={props.onDismissQuestion}
                  onJumpToTask={(taskId) =>
                    props.onJumpToTask({ taskId, projectId: s.project.id, date, number: 0, done: false })
                  }
                  onJumpToRelatedTask={(rel) =>
                    props.onJumpToTask({
                      taskId: rel.taskId,
                      projectId: s.project.id,
                      date: rel.targetDate || date,
                      number: rel.number ?? 0,
                      done: false,
                    })
                  }
                  onJumpToTodo={(todoId) => props.onJumpToTodo(todoId)}
                  {...taskHandlers}
                />
              ))}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}

import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { GitPullRequest, RotateCw, Sparkles } from 'lucide-react';
import type { ErrorAction } from '../lib/errors';
import { deriveBatchView, isBatchStale } from '../lib/plan';
import { cn } from '../lib/utils';
import type {
  BackendError,
  Batch,
  DateContext,
  ImageMeta,
  PlanQuestion,
  PlanRun,
  ProgressEvent,
  TodoItem,
} from '../types';
import { ProgressRing } from './ProgressRing';
import { QuestionCard, type ClarifyPayload } from './QuestionCard';
import { RunHistory } from './RunHistory';
import { ErrorCard, RunStatus } from './RunStatus';
import { TaskItem, type TaskCompletionPhase, type TaskHandlers } from './TaskItem';
import {
  AlertDialog, AlertDialogTrigger, AlertDialogContent, AlertDialogHeader, AlertDialogTitle,
  AlertDialogDescription, AlertDialogFooter, AlertDialogCancel, AlertDialogAction,
} from './ui/alert-dialog';
import { Button } from './ui/button';

export type { ClarifyPayload };

export interface CompletedTaskSignal {
  taskId: string;
  seq: number;
  prevOrder: string[];
  prevNextTaskId: string | null;
}

export const STRIKE_DURATION_MS = 340;
export const MOVE_DURATION_MS = 440;

export function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches);
}

interface CompletionAnimState {
  handledSeq: number;
  pinnedIds: string[] | null;
  strikingIds: string[];
  movingIds: string[];
  holdingNext: boolean;
  holdNextId: string | null;
}

const EMPTY_ANIM: CompletionAnimState = {
  handledSeq: 0,
  pinnedIds: null,
  strikingIds: [],
  movingIds: [],
  holdingNext: false,
  holdNextId: null,
};

function releaseTaskFromPinned(pinnedIds: string[], taskId: string, canonicalIds: string[]): string[] {
  const without = pinnedIds.filter((id) => id !== taskId && canonicalIds.includes(id));
  for (const id of canonicalIds) {
    if (id !== taskId && !without.includes(id)) without.push(id);
  }
  const targetIdx = canonicalIds.indexOf(taskId);
  if (targetIdx < 0) return without;
  const precedes = new Set(canonicalIds.slice(0, targetIdx));
  let insertAt = 0;
  for (let i = 0; i < without.length; i++) {
    if (precedes.has(without[i])) insertAt = i + 1;
  }
  return [...without.slice(0, insertAt), taskId, ...without.slice(insertAt)];
}

function captureCardTops(listEl: HTMLOListElement | null): Map<string, number> {
  const tops = new Map<string, number>();
  if (!listEl) return tops;
  for (const child of Array.from(listEl.children)) {
    if (!(child instanceof HTMLElement)) continue;
    const id = child.dataset.taskId;
    if (id) tops.set(id, child.getBoundingClientRect().top);
  }
  return tops;
}

function clearInlineFlipStyles(listEl: HTMLOListElement | null) {
  if (!listEl) return;
  for (const child of Array.from(listEl.children)) {
    if (!(child instanceof HTMLElement)) continue;
    child.style.transition = '';
    child.style.transform = '';
  }
}

export interface SectionHandlers extends TaskHandlers {
  onRunPlan: (projectId: string) => void;
  onReplanWithCarried: (projectId: string) => void;
  onCancelRun: (runId: string) => void;
  onDismissError: (projectId: string) => void;
  onErrorAction: (action: ErrorAction, projectId: string) => void;
  onClarifyQuestion: (payload: ClarifyPayload) => Promise<boolean>;
  onDismissQuestion: (questionId: string) => Promise<boolean>;
}

interface Props extends SectionHandlers {
  projectId: string;
  name: string;
  prMode?: boolean;
  dates: DateContext;
  date: string;
  batch: Batch | null;
  materialCount: number;
  todoById: ReadonlyMap<string, TodoItem>;
  imageById: ReadonlyMap<string, ImageMeta>;
  run: PlanRun | null;
  progress: ProgressEvent | null;
  error: BackendError | null;
  fresh: boolean;
  completedSignal?: CompletedTaskSignal | null;
  savingTaskIds?: ReadonlySet<string>;
}

/** One project's plan for the focused day: header, live status, task rail (with inline clarifications), and orphan questions. */
export const PlanSection = memo(function PlanSection({
  projectId,
  name,
  prMode = false,
  dates,
  date,
  batch,
  materialCount,
  todoById,
  imageById,
  run,
  progress,
  error,
  fresh,
  completedSignal = null,
  savingTaskIds,
  onRunPlan,
  onReplanWithCarried,
  onCancelRun,
  onDismissError,
  onErrorAction,
  onClarifyQuestion,
  onDismissQuestion,
  ...taskHandlers
}: Props) {
  const view = useMemo(() => (batch ? deriveBatchView(batch) : null), [batch]);
  const stale = batch ? isBatchStale(batch) : false;
  const unfinishedCount = view ? view.total - view.doneCount : 0;
  const moveTarget: 'today' | 'tomorrow' = date === dates.today ? 'tomorrow' : 'today';
  const questions = batch?.plan.questions ?? [];
  const summary = batch?.plan.projectSummary?.trim();

  const [anim, setAnim] = useState<CompletionAnimState>(EMPTY_ANIM);
  const [scopeKey, setScopeKey] = useState(`${projectId}::${date}`);
  const listRef = useRef<HTMLOListElement | null>(null);
  const strikingTimersRef = useRef<Map<string, number>>(new Map());
  const moveTimerRef = useRef<number | null>(null);
  const pendingFlipRef = useRef<Map<string, number> | null>(null);
  const canonicalIdsRef = useRef<string[]>([]);

  const nextScopeKey = `${projectId}::${date}`;
  if (scopeKey !== nextScopeKey) {
    setScopeKey(nextScopeKey);
    setAnim({ ...EMPTY_ANIM, handledSeq: completedSignal?.seq ?? 0 });
  }

  // Synchronously ingest a newly completed task signal before DOM commit so the
  // card stays in its original slot while its title strikethrough sweeps left→right.
  if (
    completedSignal &&
    completedSignal.seq !== anim.handledSeq &&
    view &&
    view.taskById.get(completedSignal.taskId)?.done
  ) {
    if (prefersReducedMotion()) {
      setAnim({ ...EMPTY_ANIM, handledSeq: completedSignal.seq });
    } else {
      const taskId = completedSignal.taskId;
      const canonicalIds = view.tasks.map((t) => t.id);
      const baseOrder = anim.pinnedIds ?? completedSignal.prevOrder;
      const validBase = baseOrder.filter((id) => view.taskById.has(id));
      for (const id of canonicalIds) {
        if (!validBase.includes(id)) validBase.push(id);
      }
      const prevIdx = validBase.indexOf(taskId);
      const targetIdx = canonicalIds.indexOf(taskId);
      const willMove = prevIdx >= 0 && targetIdx >= 0 && prevIdx !== targetIdx;
      const nextStriking = anim.strikingIds.includes(taskId)
        ? anim.strikingIds
        : [...anim.strikingIds, taskId];

      if (willMove) {
        const nextHoldId = anim.holdingNext
          ? anim.holdNextId === taskId
            ? null
            : anim.holdNextId
          : completedSignal.prevNextTaskId === taskId
            ? null
            : completedSignal.prevNextTaskId;
        setAnim({
          handledSeq: completedSignal.seq,
          pinnedIds: validBase,
          strikingIds: nextStriking,
          movingIds: anim.movingIds.filter((id) => id !== taskId),
          holdingNext: true,
          holdNextId: nextHoldId,
        });
      } else {
        setAnim({
          ...anim,
          handledSeq: completedSignal.seq,
          strikingIds: nextStriking,
        });
      }
    }
  }

  const canonicalIds = useMemo(() => (view ? view.tasks.map((t) => t.id) : []), [view]);
  canonicalIdsRef.current = canonicalIds;

  const displayTasks = useMemo(() => {
    if (!view) return [];
    if (!anim.pinnedIds || anim.strikingIds.length === 0) return view.tasks;
    const ordered: typeof view.tasks = [];
    const seen = new Set<string>();
    for (const id of anim.pinnedIds) {
      const t = view.taskById.get(id);
      if (t && !seen.has(id)) {
        ordered.push(t);
        seen.add(id);
      }
    }
    for (const t of view.tasks) {
      if (!seen.has(t.id)) {
        ordered.push(t);
        seen.add(t.id);
      }
    }
    return ordered;
  }, [view, anim.pinnedIds, anim.strikingIds.length]);

  const displayOrderKey = displayTasks.map((t) => t.id).join('|');

  // Cleanup all in-flight timers & inline FLIP transforms on scope change or unmount.
  useEffect(() => {
    const timers = strikingTimersRef.current;
    return () => {
      for (const timer of timers.values()) window.clearTimeout(timer);
      timers.clear();
      if (moveTimerRef.current !== null) {
        window.clearTimeout(moveTimerRef.current);
        moveTimerRef.current = null;
      }
      pendingFlipRef.current = null;
      clearInlineFlipStyles(listRef.current);
    };
  }, [projectId, date]);

  // Prune any striking/moving task that was deleted or unchecked mid-animation.
  useEffect(() => {
    if (anim.strikingIds.length === 0 && anim.movingIds.length === 0) return;
    const valid = (id: string) => Boolean(view?.taskById.get(id)?.done);
    const prunedStriking = anim.strikingIds.filter(valid);
    const prunedMoving = anim.movingIds.filter(valid);
    if (prunedStriking.length === anim.strikingIds.length && prunedMoving.length === anim.movingIds.length) {
      return;
    }
    for (const id of anim.strikingIds) {
      if (!valid(id)) {
        const timer = strikingTimersRef.current.get(id);
        if (timer !== undefined) {
          window.clearTimeout(timer);
          strikingTimersRef.current.delete(id);
        }
      }
    }
    if (prunedMoving.length === 0 && moveTimerRef.current !== null) {
      window.clearTimeout(moveTimerRef.current);
      moveTimerRef.current = null;
      pendingFlipRef.current = null;
      clearInlineFlipStyles(listRef.current);
    }
    setAnim((prev) => ({
      ...prev,
      pinnedIds: prunedStriking.length > 0 ? prev.pinnedIds : null,
      strikingIds: prunedStriking,
      movingIds: prunedMoving,
      holdingNext: prunedStriking.length > 0 || prunedMoving.length > 0 ? prev.holdingNext : false,
      holdNextId: prunedStriking.length > 0 || prunedMoving.length > 0 ? prev.holdNextId : null,
    }));
  }, [view, anim.strikingIds, anim.movingIds]);

  // Schedule Phase 1 -> Phase 2 transition for each striking task.
  useEffect(() => {
    for (const taskId of anim.strikingIds) {
      if (strikingTimersRef.current.has(taskId)) continue;
      const timer = window.setTimeout(() => {
        strikingTimersRef.current.delete(taskId);
        const currentCanonical = canonicalIdsRef.current;
        const firstTops = captureCardTops(listRef.current);

        setAnim((prev) => {
          if (!prev.strikingIds.includes(taskId)) return prev;
          const nextStriking = prev.strikingIds.filter((id) => id !== taskId);
          const wasPinned = prev.pinnedIds !== null;
          const prevPos = prev.pinnedIds ? prev.pinnedIds.indexOf(taskId) : -1;

          let nextPinned: string[] | null = null;
          if (nextStriking.length > 0 && prev.pinnedIds) {
            nextPinned = releaseTaskFromPinned(prev.pinnedIds, taskId, currentCanonical);
          }

          const nextOrder = nextPinned ?? currentCanonical;
          const nextPos = nextOrder.indexOf(taskId);
          const actuallyMoved = wasPinned && prevPos >= 0 && nextPos >= 0 && prevPos !== nextPos;

          if (actuallyMoved && !prefersReducedMotion()) {
            pendingFlipRef.current = firstTops;
            const nextMoving = prev.movingIds.includes(taskId)
              ? prev.movingIds
              : [...prev.movingIds, taskId];
            return {
              ...prev,
              pinnedIds: nextPinned,
              strikingIds: nextStriking,
              movingIds: nextMoving,
              holdingNext: true,
            };
          }

          const stillActive = nextStriking.length > 0 || prev.movingIds.length > 0;
          return {
            ...prev,
            pinnedIds: nextPinned,
            strikingIds: nextStriking,
            holdingNext: stillActive ? prev.holdingNext : false,
            holdNextId: stillActive ? prev.holdNextId : null,
          };
        });
      }, STRIKE_DURATION_MS);
      strikingTimersRef.current.set(taskId, timer);
    }
  }, [anim.strikingIds]);

  // Execute Phase 2 FLIP glide right after React commits the reordered list.
  useLayoutEffect(() => {
    const firstTops = pendingFlipRef.current;
    if (!firstTops) return;
    pendingFlipRef.current = null;

    const listEl = listRef.current;
    const finishMove = () => {
      moveTimerRef.current = null;
      clearInlineFlipStyles(listRef.current);
      setAnim((prev) => ({
        ...prev,
        movingIds: [],
        holdingNext: prev.strikingIds.length > 0 ? prev.holdingNext : false,
        holdNextId: prev.strikingIds.length > 0 ? prev.holdNextId : null,
      }));
    };

    if (!listEl || prefersReducedMotion()) {
      clearInlineFlipStyles(listEl);
      finishMove();
      return;
    }

    const items: HTMLElement[] = [];
    for (const child of Array.from(listEl.children)) {
      if (child instanceof HTMLElement && child.dataset.taskId) {
        child.style.transition = 'none';
        child.style.transform = '';
        items.push(child);
      }
    }

    const moved: HTMLElement[] = [];
    for (const el of items) {
      const id = el.dataset.taskId!;
      const firstTop = firstTops.get(id);
      if (firstTop === undefined) {
        el.style.transition = '';
        continue;
      }
      const lastTop = el.getBoundingClientRect().top;
      const deltaY = firstTop - lastTop;
      if (Math.abs(deltaY) > 0.5) {
        el.style.transform = `translateY(${deltaY}px)`;
        moved.push(el);
      } else {
        el.style.transition = '';
      }
    }

    if (moved.length > 0) {
      void listEl.offsetHeight;
      for (const el of moved) {
        el.style.transition = `transform ${MOVE_DURATION_MS}ms var(--ease-out-quint)`;
        el.style.transform = 'translateY(0)';
      }
    }

    if (moveTimerRef.current !== null) {
      window.clearTimeout(moveTimerRef.current);
    }
    moveTimerRef.current = window.setTimeout(finishMove, MOVE_DURATION_MS + 30);
  }, [displayOrderKey]);

  const effectiveNextTaskId = anim.holdingNext
    ? anim.holdNextId && view?.taskById.has(anim.holdNextId) && !view.taskById.get(anim.holdNextId)?.done
      ? anim.holdNextId
      : null
    : view?.nextTaskId ?? null;

  const anyCompletionAnim = anim.strikingIds.length > 0 || anim.movingIds.length > 0;

  // Attach blocking questions directly to their specific task(s); only unattached questions stay in the bottom section.
  const { questionsByTaskId, orphanQuestions } = useMemo(() => {
    const byTask = new Map<string, PlanQuestion[]>();
    const orphans: PlanQuestion[] = [];
    for (const q of questions) {
      const matched = (q.blockedTaskIds ?? []).filter((id) => view?.taskById.has(id));
      if (matched.length === 0) {
        orphans.push(q);
      } else {
        for (const tid of matched) {
          const list = byTask.get(tid);
          if (list) list.push(q);
          else byTask.set(tid, [q]);
        }
      }
    }
    return { questionsByTaskId: byTask, orphanQuestions: orphans };
  }, [questions, view]);

  return (
    <section id={`section-${projectId}`} className="group/section scroll-mt-8">
      <header className="flex min-h-8 items-center gap-2.5">
        <h2 className="min-w-0 truncate font-display text-project font-bold text-ink">{name}</h2>
        {prMode && (
          <span
            title="已开启 PR 模式：外部 AI 标记完成时须登记 PR 编号并说明完成情况"
            className="inline-flex shrink-0 items-center gap-1 rounded-full border border-emerald-200/80 bg-emerald-50 px-2.5 py-0.5 text-meta font-medium text-emerald-700"
          >
            <GitPullRequest className="size-3 text-emerald-600" />
            PR 模式
          </span>
        )}
        {view && view.total > 0 && (
          <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-hairline bg-white px-2.5 py-0.5 text-meta font-medium tabular-nums text-zinc-600 shadow-card">
            <ProgressRing value={view.doneCount} total={view.total} size={13} />
            {view.doneCount}/{view.total}
          </span>
        )}
        {stale && !run && (
          <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-sky-200/80 bg-sky-50 px-2.5 py-0.5 text-meta font-medium text-sky-700">
            <span className="size-1.5 rounded-full bg-sky-500" />
            待更新
          </span>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <RunHistory
            projectId={projectId}
            dates={dates}
            className="opacity-0 group-hover/section:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100"
          />
          {batch && unfinishedCount > 0 && !run && (
            <AlertDialog>
              <AlertDialogTrigger asChild>
                <Button size="sm" variant="ghost" title="按最新代码重新生成所有未完成任务"
                  className={cn(!stale && 'opacity-0 transition-opacity group-hover/section:opacity-100 focus-visible:opacity-100')}>
                  <RotateCw />
                  重新规划
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>重新生成 {unfinishedCount} 个未完成任务？</AlertDialogTitle>
                  <AlertDialogDescription>
                    按当前代码重写 Prompt。本版澄清不会带入新版，问答将收进历史。已完成任务保持原样。
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>取消</AlertDialogCancel>
                  <AlertDialogAction onClick={() => onReplanWithCarried(projectId)}>重新生成</AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          )}
          {batch && stale && !run && (
            <Button size="sm" variant="secondary" title="仅规划新增或修改的素材，保留未受影响的既有任务" onClick={() => onRunPlan(projectId)}>
              <Sparkles />
              规划增量
            </Button>
          )}
        </div>
      </header>

      {summary && (
        <p key={summary} className="mt-2 max-w-[70ch] text-[13.5px] leading-[1.65] text-zinc-600 animate-text-blur">
          {summary}
        </p>
      )}

      {run && <RunStatus className="mt-4" run={run} progress={progress} onCancel={onCancelRun} />}

      {error && !run && (
        <ErrorCard
          className="mt-4"
          error={error}
          onAction={(action) => onErrorAction(action, projectId)}
          onRetry={() => onRunPlan(projectId)}
          onDismiss={() => onDismissError(projectId)}
        />
      )}

      {!batch && !run && !error && materialCount > 0 && (
        <div className="mt-4 flex items-center gap-3 rounded-2xl border border-dashed border-zinc-300 bg-white/80 px-5 py-4 shadow-card animate-blur-in">
          <span className="text-body text-zinc-600">
            <span className="font-semibold tabular-nums text-ink">{materialCount}</span> 条素材待规划
          </span>
          <Button size="sm" variant="primary" className="ml-auto" onClick={() => onRunPlan(projectId)}>
            生成计划
          </Button>
        </div>
      )}

      {view && displayTasks.length > 0 && (
        <ol ref={listRef} className={cn('space-y-3.5', summary ? 'mt-5' : 'mt-4', run && 'opacity-60 transition-opacity')}>
          {displayTasks.map((task, i) => {
            const completionPhase: TaskCompletionPhase = anim.strikingIds.includes(task.id)
              ? 'striking'
              : anim.movingIds.includes(task.id)
                ? 'moving'
                : 'idle';
            return (
              <TaskItem
                key={task.id}
                projectId={projectId}
                dates={dates}
                date={date}
                task={task}
                number={view.numberById.get(task.id) ?? i + 1}
                isNext={task.id === effectiveNextTaskId}
                isLast={i === displayTasks.length - 1}
                view={view}
                questions={questionsByTaskId.get(task.id) ?? []}
                running={Boolean(run)}
                todoById={todoById}
                imageById={imageById}
                moveTarget={moveTarget}
                fresh={fresh}
                index={i}
                completionPhase={completionPhase}
                savingDone={Boolean(savingTaskIds?.has(task.id))}
                suppressEnterAnim={anyCompletionAnim}
                onClarifyQuestion={onClarifyQuestion}
                onRunPlan={() => onRunPlan(projectId)}
                {...taskHandlers}
              />
            );
          })}
        </ol>
      )}

      {view && view.tasks.length === 0 && orphanQuestions.length === 0 && (
        <p className="mt-4 text-ui text-zinc-400">本次没有需要执行的任务</p>
      )}

      {orphanQuestions.length > 0 && view && (
        <OrphanQuestionList
          projectId={projectId}
          date={date}
          questions={orphanQuestions}
          running={Boolean(run)}
          todoById={todoById}
          onRunPlan={() => onRunPlan(projectId)}
          onClarifyQuestion={onClarifyQuestion}
          onDismissQuestion={onDismissQuestion}
          onJumpToTodo={taskHandlers.onJumpToTodo}
          onWarning={taskHandlers.onWarning}
        />
      )}
    </section>
  );
});

function OrphanQuestionList({
  projectId,
  date,
  questions,
  running,
  todoById,
  onRunPlan,
  onClarifyQuestion,
  onDismissQuestion,
  onJumpToTodo,
  onWarning,
}: {
  projectId: string;
  date: string;
  questions: PlanQuestion[];
  running: boolean;
  todoById: ReadonlyMap<string, TodoItem>;
  onRunPlan: () => void;
  onClarifyQuestion: (payload: ClarifyPayload) => Promise<boolean>;
  onDismissQuestion: (questionId: string) => Promise<boolean>;
  onJumpToTodo: (todoId: string) => void;
  onWarning: (message: string) => void;
}) {
  const answeredCount = questions.filter((q) => q.answer?.trim()).length;
  const pendingCount = questions.length - answeredCount;

  return (
    <div
      className={cn(
        'mt-6 rounded-2xl border p-4 transition-colors duration-200',
        pendingCount > 0 ? 'border-amber-200/80 bg-amber-50/45' : 'border-emerald-200/75 bg-emerald-50/35',
      )}
    >
      <div
        className={cn(
          'mb-3 flex items-center gap-2 text-ui font-semibold',
          pendingCount > 0 ? 'text-amber-900' : 'text-emerald-800',
        )}
      >
        <span className={cn('size-2 rounded-full transition-colors duration-200', pendingCount > 0 ? 'bg-amber-500' : 'bg-emerald-500')} />
        <span key={pendingCount > 0 ? 'pending' : 'done'} className="inline-block animate-text-blur">
          {pendingCount > 0 ? '待你确认' : '已全部补充'}
        </span>
        <span className={cn('tabular-nums font-normal', pendingCount > 0 ? 'text-amber-700/75' : 'text-emerald-700/75')}>
          {answeredCount > 0 ? `${answeredCount}/${questions.length}` : `${questions.length} 项`}
        </span>
        {answeredCount > 0 && !running && (
          <Button
            size="xs"
            variant={pendingCount === 0 ? 'primary' : 'secondary'}
            className="ml-auto"
            onClick={onRunPlan}
          >
            <RotateCw />
            生成任务
          </Button>
        )}
      </div>
      <ul className="space-y-2.5">
        {questions.map((q) => {
          const sourceTodoId = (q.sourceIds ?? []).find((id) => todoById.has(id));
          return (
            <li key={q.id}>
              <QuestionCard
                projectId={projectId}
                date={date}
                question={q}
                running={running}
                sourceTodoId={sourceTodoId}
                onClarifyQuestion={onClarifyQuestion}
                onDismiss={onDismissQuestion}
                onRunPlan={onRunPlan}
                onJumpToTodo={onJumpToTodo}
                onWarning={onWarning}
              />
            </li>
          );
        })}
      </ul>
    </div>
  );
}

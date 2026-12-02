import type { Batch, ImageMeta, PlanQuestion, PlanTask, TodoItem } from '../types';

export interface BatchView {
  /** Copy order: ready tasks, blocked tasks, then completed tasks. */
  tasks: PlanTask[];
  readyCount: number;
  numberById: Map<string, number>;
  taskById: Map<string, PlanTask>;
  /** Source todos that the planner split into several tasks. */
  splitSourceIds: Set<string>;
  /** First unfinished, unblocked task — the one to copy next. */
  nextTaskId: string | null;
  doneCount: number;
  total: number;
}

export function deriveBatchView(batch: Batch): BatchView {
  const all = batch.plan.tasks ?? [];
  const taskById = new Map<string, PlanTask>();
  for (const t of all) taskById.set(t.id, t);

  const ready: PlanTask[] = [];
  const seen = new Set<string>();
  for (const id of batch.readyTaskIds ?? []) {
    const task = taskById.get(id);
    if (task && !task.done && !task.blocked && !seen.has(id)) {
      ready.push(task);
      seen.add(id);
    }
  }
  for (const t of all) {
    if (!t.done && !t.blocked && !seen.has(t.id)) {
      ready.push(t);
      seen.add(t.id);
    }
  }
  const blocked = all.filter((t) => !t.done && t.blocked);
  const done = all
    .map((task, idx) => ({ task, idx }))
    .filter((entry) => entry.task.done)
    .sort((a, b) => {
      const aOrder = typeof a.task.doneOrder === 'number' && a.task.doneOrder > 0 ? a.task.doneOrder : 0;
      const bOrder = typeof b.task.doneOrder === 'number' && b.task.doneOrder > 0 ? b.task.doneOrder : 0;
      if (aOrder === 0 && bOrder === 0) return a.idx - b.idx;
      if (aOrder === 0) return -1;
      if (bOrder === 0) return 1;
      return aOrder - bOrder || a.idx - b.idx;
    })
    .map((entry) => entry.task);
  const tasks = [...ready, ...blocked, ...done];

  // Separate permanent task number from display/execution card order.
  // Use the backend's monotonic project number when present; otherwise assign
  // deterministic fallback numbers from the original plan array `all` (never
  // from post-sort `tasks`) so completing or reordering cards never shifts #n.
  const numberById = new Map<string, number>();
  const usedNumbers = new Set<number>();
  for (const t of all) {
    if (typeof t.number === 'number' && t.number > 0) {
      numberById.set(t.id, t.number);
      usedNumbers.add(t.number);
    }
  }
  let nextFallback = 1;
  for (const t of all) {
    if (numberById.has(t.id)) continue;
    while (usedNumbers.has(nextFallback)) nextFallback++;
    numberById.set(t.id, nextFallback);
    usedNumbers.add(nextFallback);
    nextFallback++;
  }

  const splitSourceIds = new Set<string>();
  for (const d of batch.plan.dispositions ?? []) {
    if ((d.taskIds?.length ?? 0) > 1) splitSourceIds.add(d.todoId);
  }


  return {
    tasks,
    readyCount: ready.length,
    numberById,
    taskById,
    splitSourceIds,
    nextTaskId: ready[0]?.id ?? null,
    doneCount: done.length,
    total: tasks.length,
  };
}

export function isBatchStale(batch: Batch): boolean {
  return batch.inputRevision !== batch.currentInputRevision;
}

/** Transitive unfinished downstream tasks that depend on `taskId` (deferred together as a unit). */
export function downstreamDependentIds(taskId: string, tasks: readonly PlanTask[]): string[] {
  const selected = new Set<string>([taskId]);
  let added = true;
  while (added) {
    added = false;
    for (const t of tasks) {
      if (selected.has(t.id) || t.done) continue;
      if ((t.dependencyIds ?? []).some((dep) => selected.has(dep))) {
        selected.add(t.id);
        added = true;
      }
    }
  }
  selected.delete(taskId);
  return [...selected];
}

export type TaskGroupKind = 'merge' | 'split' | 'regroup';

export function taskGroup(
  task: PlanTask,
  splitSourceIds: ReadonlySet<string>,
): { kind: TaskGroupKind; count: number } | null {
  const count = task.sourceIds?.length ?? 0;
  const merged = count > 1;
  const split = (task.sourceIds ?? []).some((id) => splitSourceIds.has(id));
  if (merged && split) return { kind: 'regroup', count };
  if (merged) return { kind: 'merge', count };
  if (split) return { kind: 'split', count };
  return null;
}

export interface TaskRef {
  taskId: string;
  number: number;
  projectId: string;
  date: string;
  done: boolean;
}

export interface TodoPlanInfo {
  refs: TaskRef[];
  hasQuestion: boolean;
}

/** Maps each material (todo) to the plan tasks and questions it fed into. */
export function buildTodoPlanIndex(batches: Batch[]): Map<string, TodoPlanInfo> {
  const index = new Map<string, TodoPlanInfo>();
  const entry = (todoId: string) => {
    let e = index.get(todoId);
    if (!e) {
      e = { refs: [], hasQuestion: false };
      index.set(todoId, e);
    }
    return e;
  };

  for (const batch of batches) {
    const view = deriveBatchView(batch);
    const linked = new Map<string, Set<string>>();
    const link = (todoId: string, taskId: string) => {
      let set = linked.get(todoId);
      if (!set) {
        set = new Set();
        linked.set(todoId, set);
      }
      set.add(taskId);
    };
    const openQuestionIds = new Set(
      (batch.plan.questions ?? []).filter((q) => !q.answer?.trim()).map((q) => q.id),
    );
    for (const t of view.tasks) for (const sid of t.sourceIds ?? []) link(sid, t.id);
    for (const d of batch.plan.dispositions ?? []) {
      for (const tid of d.taskIds ?? []) if (view.taskById.has(tid)) link(d.todoId, tid);
      if ((d.questionIds ?? []).some((qid) => openQuestionIds.has(qid))) entry(d.todoId).hasQuestion = true;
    }
    for (const q of batch.plan.questions ?? []) {
      if (q.answer?.trim()) continue;
      for (const sid of q.sourceIds ?? []) entry(sid).hasQuestion = true;
    }
    for (const [todoId, taskIds] of linked) {
      const e = entry(todoId);
      for (const tid of taskIds) {
        const task = view.taskById.get(tid);
        e.refs.push({
          taskId: tid,
          number: view.numberById.get(tid) ?? 0,
          projectId: batch.projectId,
          date: batch.targetDate,
          done: Boolean(task?.done),
        });
      }
      e.refs.sort((a, b) => a.number - b.number);
    }
  }
  return index;
}

export function buildImageIndex(todos: TodoItem[], batches: Batch[]): Map<string, ImageMeta> {
  const map = new Map<string, ImageMeta>();
  for (const b of batches) for (const im of b.sourceImages ?? []) map.set(im.id, im);
  for (const t of todos) for (const im of t.images) map.set(im.id, im);
  return map;
}

export function triggerLabel(trigger: string): string {
  switch (trigger) {
    case 'nightly':
      return '夜间';
    case 'auto_today':
      return '自动';
    default:
      return '手动';
  }
}

export type PlanPhase = 0 | 1 | 2 | 3;

/** queued/checkingRuntime/starting → 准备 · planning/readingProject/thinking → 探索代码 · generating → 生成计划 · validating → 校验 */
export function stagePhase(stage: string | undefined): PlanPhase {
  switch (stage) {
    case 'planning':
    case 'readingProject':
    case 'thinking':
      return 1;
    case 'generating':
      return 2;
    case 'validating':
      return 3;
    default:
      return 0;
  }
}

export const PLAN_PHASES = ['准备', '探索代码', '生成计划', '校验'] as const;

export function extractQuestionOptions(q: PlanQuestion): string[] {
  const fromModel: string[] = [];
  const seen = new Set<string>();
  for (const raw of q.options ?? []) {
    const opt = raw.trim();
    if (!opt) continue;
    const key = opt.toLowerCase();
    if (key === '其他' || key === 'other' || seen.has(key)) continue;
    seen.add(key);
    fromModel.push(opt);
    if (fromModel.length === 4) break;
  }
  if (fromModel.length > 0) return fromModel;

  // Conservative fallback for legacy plans generated before `options` existed.
  const text = q.question.trim().replace(/[？?。！!]+$/, '').trim();
  const haishiParts = text.split(/[，,、\s]*还是[，,、\s]*/);
  if (haishiParts.length === 2) {
    let left = haishiParts[0].trim();
    const right = haishiParts[1].trim();
    // If left contains an intro clause ending in "：" or "，", keep the core choice segment when clear.
    const colonIdx = Math.max(left.lastIndexOf('：'), left.lastIndexOf(':'));
    if (colonIdx !== -1 && left.length - colonIdx - 1 >= 2) {
      left = left.slice(colonIdx + 1).trim();
    }
    left = left.replace(/^(请问|需要|是否需要|应该|打算|要|是)\s*/, '').trim() || left;
    if (left.length >= 2 && left.length <= 28 && right.length >= 2 && right.length <= 28 && left !== right) {
      return [left, right];
    }
  }
  if (/是否|要不要|需不需要/.test(text) && !text.includes('还是')) {
    return ['需要', '不需要'];
  }
  if (/能否|可否|能不能|可不可以/.test(text) && !text.includes('还是')) {
    return ['可以', '不可以'];
  }
  return [];
}

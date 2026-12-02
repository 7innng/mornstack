// @vitest-environment jsdom
import React, { act, createRef } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { Composer, type ComposerHandle } from '../src/components/Composer';
import {
  MOVE_DURATION_MS,
  PlanSection,
  STRIKE_DURATION_MS,
  type CompletedTaskSignal,
} from '../src/components/PlanSection';
import { TaskItem } from '../src/components/TaskItem';
import { buildTodoPlanIndex, deriveBatchView } from '../src/lib/plan';
import type { Batch, PlanTask } from '../src/types';

let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});

test('keyboard asks; only the regenerate button submits an adjustment', async () => {
  const ref = createRef<ComposerHandle>();
  const target = {id:'a', number:1, title:'导出', projectId:'p', projectName:'报表', blocked:false};
  const ask = vi.fn(async () => true);
  const adjust = vi.fn(async () => true);
  await act(async () => root.render(<Composer ref={ref} selectedTasks={[target]} mentionTasks={[target]}
    completedNumbers={new Set()} onSelectedTasksChange={() => {}} askingTask={false}
    captureDisabled={false} targetDateLabel="今日" onSubmit={vi.fn()} onWarning={vi.fn()}
    onAskTasks={ask} onAdjustTasks={adjust} />));
  await act(async () => ref.current!.prefillText('现在支持 CSV 吗？'));
  await act(async () => host.querySelector('textarea')!.dispatchEvent(
    new KeyboardEvent('keydown',{key:'Enter',metaKey:true,bubbles:true})));
  expect(ask).toHaveBeenCalledWith({projectId:'p', taskIds:['a'], question:'现在支持 CSV 吗？', drafts:[]});
  expect(adjust).not.toHaveBeenCalled();
  await act(async () => ref.current!.prefillText('增加 CSV'));
  const regenerate = [...host.querySelectorAll('button')].find(b => b.textContent === '重新生成')!;
  await act(async () => regenerate.click());
  expect(adjust).toHaveBeenCalledWith({projectId:'p', taskIds:['a'], text:'增加 CSV', drafts:[]});
});

test('history is read-only; a current suggestion only fills the selected task', async () => {
  const task: PlanTask = {id:'a',title:'导出',prompt:'输出报表',blocked:false,done:false,sourceIds:[],
    dependencyIds:[],imageIds:[],evidence:[],discussions:[
      {id:'q1',question:'旧版问题',answer:'旧版答案',suggestedAdjustment:'旧建议',createdAt:'',archived:true},
      {id:'q2',question:'本版问题',answer:'本版答案',suggestedAdjustment:'添加 CSV',createdAt:''}]};
  const doneTask = {...task, id:'done', done:true};
  const batch = {readyTaskIds:['a','done'],plan:{tasks:[doneTask,task],dispositions:[]}} as Batch;
  const view = deriveBatchView(batch);
  expect([view.nextTaskId,view.readyCount,view.doneCount]).toEqual(['a',1,1]);
  const target = vi.fn();
  await act(async () => root.render(<ul><TaskItem task={task} view={view} date="2026-12-01"
    dates={{today:'2026-12-01',tomorrow:'2026-12-02'}} projectId="p" number={1} isNext isLast
    questions={[]} running={false} todoById={new Map()} imageById={new Map()} moveTarget="tomorrow"
    fresh={false} index={0} onClarifyQuestion={vi.fn()} onRunPlan={vi.fn()} onDelete={vi.fn()}
    onDefer={vi.fn()} onToggleDone={vi.fn()} onJumpToTodo={vi.fn()} onJumpToTask={vi.fn()}
    onPreviewImage={vi.fn()} onWarning={vi.fn()} onTargetTask={target}/></ul>));
  const click = async (label:string) => {
    const button = [...host.querySelectorAll('button')].find(b=>b.textContent?.startsWith(label));
    expect(button).toBeTruthy();
    await act(async () => button!.click());
  };
  expect(host.textContent).not.toContain('旧版答案');
  await click('历史问答');
  expect(host.textContent).toContain('旧版答案');
  expect(host.textContent).not.toContain('填入调整');
  await click('本版问答');
  await click('填入调整');
  expect(target).toHaveBeenCalledWith('a','添加 CSV');
});

function mkTask(id: string, title: string, extra: Partial<PlanTask> = {}): PlanTask {
  return {
    id,
    title,
    prompt: `执行 ${title}`,
    sourceIds: ['todo-1'],
    imageIds: [],
    dependencyIds: [],
    evidence: [],
    blocked: false,
    done: false,
    ...extra,
  };
}

function mkBatch(tasks: PlanTask[], readyTaskIds?: string[]): Batch {
  return {
    runId: 'run-1',
    projectId: 'p1',
    targetDate: '2026-12-01',
    inputRevision: 1,
    currentInputRevision: 1,
    createdAt: '2026-12-01T00:00:00Z',
    sourceImages: [],
    readyTaskIds: readyTaskIds ?? tasks.filter((t) => !t.done && !t.blocked).map((t) => t.id),
    plan: {
      projectSummary: '测试计划',
      tasks,
      questions: [],
      dispositions: [{ todoId: 'todo-1', taskIds: tasks.map((t) => t.id), questionIds: [] }],
    },
  };
}

test('deriveBatchView keeps legacy completed items first, appends newer completions by doneOrder, and shares numbering', () => {
  const legacyA = mkTask('legacy-a', '历史完成 A', { done: true });
  const legacyB = mkTask('legacy-b', '历史完成 B', { done: true });
  const done1 = mkTask('done-1', '已完成 1', { done: true, doneOrder: 1 });
  const r1 = mkTask('r1', '准备任务 1');
  const r2 = mkTask('r2', '准备任务 2');
  const blk = mkTask('blk', '阻塞任务', { blocked: true });

  const initial = mkBatch([done1, r1, legacyA, r2, blk, legacyB], ['r1', 'r2']);
  const v0 = deriveBatchView(initial);
  expect(v0.tasks.map((t) => t.id)).toEqual(['r1', 'r2', 'blk', 'legacy-a', 'legacy-b', 'done-1']);

  // Complete r2 before r1 (different from original plan order) -> lands at very end.
  const afterR2 = mkBatch([done1, r1, legacyA, { ...r2, done: true, doneOrder: 2 }, blk, legacyB], ['r1']);
  const v1 = deriveBatchView(afterR2);
  expect(v1.tasks.map((t) => t.id)).toEqual(['r1', 'blk', 'legacy-a', 'legacy-b', 'done-1', 'r2']);

  // Complete r1 next -> lands after r2.
  const afterR1 = mkBatch(
    [done1, { ...r1, done: true, doneOrder: 3 }, legacyA, { ...r2, done: true, doneOrder: 2 }, blk, legacyB],
    [],
  );
  const v2 = deriveBatchView(afterR1);
  expect(v2.tasks.map((t) => t.id)).toEqual(['blk', 'legacy-a', 'legacy-b', 'done-1', 'r2', 'r1']);

  // Reloading/re-deriving keeps exact same order and source reference numbering.
  const v2Reloaded = deriveBatchView(structuredClone(afterR1));
  expect(v2Reloaded.tasks.map((t) => t.id)).toEqual(['blk', 'legacy-a', 'legacy-b', 'done-1', 'r2', 'r1']);
  const todoIndex = buildTodoPlanIndex([afterR1]);
  const refs = todoIndex.get('todo-1')!.refs;
  for (const ref of refs) {
    expect(ref.number).toBe(v2Reloaded.numberById.get(ref.taskId));
  }

  // Uncheck done1 -> returns to unfinished ready group; re-complete -> appends to end.
  const afterUncheck = mkBatch(
    [
      { ...done1, done: false, doneOrder: undefined },
      { ...r1, done: true, doneOrder: 3 },
      legacyA,
      { ...r2, done: true, doneOrder: 2 },
      blk,
      legacyB,
    ],
    ['done-1'],
  );
  expect(deriveBatchView(afterUncheck).tasks.map((t) => t.id)).toEqual([
    'done-1',
    'blk',
    'legacy-a',
    'legacy-b',
    'r2',
    'r1',
  ]);
  const afterRecomplete = mkBatch(
    [
      { ...done1, done: true, doneOrder: 4 },
      { ...r1, done: true, doneOrder: 3 },
      legacyA,
      { ...r2, done: true, doneOrder: 2 },
      blk,
      legacyB,
    ],
    [],
  );
  expect(deriveBatchView(afterRecomplete).tasks.map((t) => t.id)).toEqual([
    'blk',
    'legacy-a',
    'legacy-b',
    'r2',
    'r1',
    'done-1',
  ]);
});

test('stable task numbering never shifts when completing, uncompleting, or reordering cards', () => {
  const a = mkTask('a', '任务 A', { number: 1 });
  const b = mkTask('b', '任务 B', { number: 2 });
  const c = mkTask('c', '任务 C', { number: 3 });

  const v0 = deriveBatchView(mkBatch([a, b, c]));
  expect(v0.tasks.map((t) => `#${v0.numberById.get(t.id)} ${t.id}`)).toEqual(['#1 a', '#2 b', '#3 c']);

  // Complete A -> card moves to bottom, but numbers stay #2 b, #3 c, #1 a!
  const v1 = deriveBatchView(mkBatch([{ ...a, done: true, doneOrder: 1 }, b, c], ['b', 'c']));
  expect(v1.tasks.map((t) => `#${v1.numberById.get(t.id)} ${t.id}`)).toEqual(['#2 b', '#3 c', '#1 a']);

  // Even without explicit backend `number`, fallback derives from original `plan.tasks` order, NOT post-sort order.
  const noNumA = mkTask('fa', '无号 A');
  const noNumB = mkTask('fb', '无号 B');
  const noNumC = mkTask('fc', '无号 C');
  const vf0 = deriveBatchView(mkBatch([noNumA, noNumB, noNumC]));
  const vf1 = deriveBatchView(mkBatch([{ ...noNumA, done: true, doneOrder: 1 }, noNumB, noNumC], ['fb', 'fc']));
  expect(vf0.numberById.get('fb')).toBe(2);
  expect(vf1.numberById.get('fb')).toBe(2);
  expect(vf1.numberById.get('fc')).toBe(3);
  expect(vf1.numberById.get('fa')).toBe(1);
});

test('TaskItem displays cross-day related task chip, PR badge, and completion note', async () => {
  const jumpRelated = vi.fn();
  const doneTask = mkTask('t2', '导出改五阶段汇总', {
    number: 7,
    done: true,
    doneOrder: 1,
    prNumber: '#128',
    prUrl: 'https://github.com/7innng/mornstack/pull/128',
    completionNote: '已切换五阶段口径并补充回归测试',
    completedBy: 'ai',
    relatedTasks: [
      { taskId: 'y1', number: 12, targetDate: '2026-11-30', title: '报价五阶段', reason: '共用五阶段口径' },
    ],
  });
  const openTask = mkTask('t1', '报价五阶段', {
    number: 5,
    relatedTasks: [
      { taskId: 'y1', number: 12, targetDate: '2026-11-30', title: '报价五阶段', reason: '共用五阶段口径' },
    ],
  });
  const batch = mkBatch([openTask, doneTask], ['t1']);
  const view = deriveBatchView(batch);

  await act(async () =>
    root.render(
      <ul>
        <TaskItem
          task={openTask}
          view={view}
          date="2026-12-01"
          dates={{ today: '2026-12-01', tomorrow: '2026-12-02' }}
          projectId="p1"
          number={5}
          isNext
          isLast={false}
          questions={[]}
          running={false}
          todoById={new Map()}
          imageById={new Map()}
          moveTarget="tomorrow"
          fresh={false}
          index={0}
          onClarifyQuestion={vi.fn()}
          onRunPlan={vi.fn()}
          onDelete={vi.fn()}
          onDefer={vi.fn()}
          onToggleDone={vi.fn()}
          onJumpToTodo={vi.fn()}
          onJumpToTask={vi.fn()}
          onJumpToRelatedTask={jumpRelated}
          onPreviewImage={vi.fn()}
          onWarning={vi.fn()}
          onTargetTask={vi.fn()}
        />
        <TaskItem
          task={doneTask}
          view={view}
          date="2026-12-01"
          dates={{ today: '2026-12-01', tomorrow: '2026-12-02' }}
          projectId="p1"
          number={7}
          isNext={false}
          isLast
          questions={[]}
          running={false}
          todoById={new Map()}
          imageById={new Map()}
          moveTarget="tomorrow"
          fresh={false}
          index={1}
          onClarifyQuestion={vi.fn()}
          onRunPlan={vi.fn()}
          onDelete={vi.fn()}
          onDefer={vi.fn()}
          onToggleDone={vi.fn()}
          onJumpToTodo={vi.fn()}
          onJumpToTask={vi.fn()}
          onJumpToRelatedTask={jumpRelated}
          onPreviewImage={vi.fn()}
          onWarning={vi.fn()}
          onTargetTask={vi.fn()}
        />
      </ul>,
    ),
  );

  expect(host.textContent).toContain('与昨日 #12 相关');
  expect(host.textContent).toContain('PR #128');
  expect(host.textContent).toContain('已切换五阶段口径并补充回归测试');

  const crossBtn = [...host.querySelectorAll('button')].find((b) => b.textContent?.includes('与昨日 #12 相关'))!;
  expect(crossBtn).toBeTruthy();
  await act(async () => crossBtn.click());
  expect(jumpRelated).toHaveBeenCalledWith(
    expect.objectContaining({ taskId: 'y1', number: 12, targetDate: '2026-11-30' }),
  );
});

test('PlanSection plays in-place strikethrough then ease-out FLIP to the end, handles last-item strike-only, reduced motion, and saving guard', async () => {
  vi.useFakeTimers();
  let reducedMotion = false;
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query === '(prefers-reduced-motion: reduce)' ? reducedMotion : false,
    media: query,
    onchange: null,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }));
  // Stub getBoundingClientRect based on DOM order so FLIP computes real deltaY.
  const origRect = HTMLElement.prototype.getBoundingClientRect;
  HTMLElement.prototype.getBoundingClientRect = function () {
    const li = this.closest?.('li[data-task-id]');
    if (li === this && this.parentElement) {
      const idx = Array.from(this.parentElement.children).indexOf(this);
      const top = idx * 80;
      return { top, bottom: top + 64, left: 0, right: 400, width: 400, height: 64, x: 0, y: top, toJSON: () => ({}) };
    }
    return origRect.call(this);
  };

  try {
    const onToggleDone = vi.fn();
    const renderSection = async (
      batch: Batch,
      completedSignal: CompletedTaskSignal | null = null,
      savingTaskIds?: ReadonlySet<string>,
    ) => {
      await act(async () =>
        root.render(
          <PlanSection
            projectId="p1"
            name="测试项目"
            dates={{ today: '2026-12-01', tomorrow: '2026-12-02' }}
            date="2026-12-01"
            batch={batch}
            materialCount={1}
            todoById={new Map()}
            imageById={new Map()}
            run={null}
            progress={null}
            error={null}
            fresh={false}
            completedSignal={completedSignal}
            savingTaskIds={savingTaskIds}
            onRunPlan={vi.fn()}
            onReplanWithCarried={vi.fn()}
            onCancelRun={vi.fn()}
            onDismissError={vi.fn()}
            onErrorAction={vi.fn()}
            onClarifyQuestion={vi.fn(async () => true)}
            onDismissQuestion={vi.fn(async () => true)}
            onToggleDone={onToggleDone}
            onDefer={vi.fn()}
            onDelete={vi.fn(async () => true)}
            onTargetTask={vi.fn()}
            onJumpToTask={vi.fn()}
            onJumpToTodo={vi.fn()}
            onPreviewImage={vi.fn()}
            onWarning={vi.fn()}
          />,
        ),
      );
    };

    const getOrder = () =>
      Array.from(host.querySelectorAll<HTMLLIElement>('li[data-task-id]')).map((el) => el.dataset.taskId!);
    const getEl = (id: string) => host.querySelector<HTMLLIElement>(`li[data-task-id="${id}"]`)!;

    const tA = mkTask('a', '第一项任务');
    const tB = mkTask('b', '第二项非常长会换行的任务标题');
    const tDone1 = mkTask('d1', '已有完成 1', { done: true, doneOrder: 1 });
    const tDone2 = mkTask('d2', '已有完成 2', { done: true, doneOrder: 2 });

    const b0 = mkBatch([tA, tB, tDone1, tDone2], ['a', 'b']);
    await renderSection(b0);
    // Initial load: already completed items render statically with idle phase.
    expect(getOrder()).toEqual(['a', 'b', 'd1', 'd2']);
    expect(getEl('d1').dataset.completionPhase).toBe('idle');
    expect(getEl('d1').querySelector('[data-task-title]')?.className).toContain('line-through');

    // Duplicate-submit guard while saving: StepCheck ignores click when task is in savingTaskIds.
    await renderSection(b0, null, new Set(['b']));
    const bCheck = getEl('b').querySelector<HTMLButtonElement>('button[role="checkbox"]')!;
    await act(async () => bCheck.click());
    expect(onToggleDone).not.toHaveBeenCalled();

    // Complete task 'b' (second ready task, out of plan order) after save succeeds.
    const b1 = mkBatch([tA, { ...tB, done: true, doneOrder: 3 }, tDone1, tDone2], ['a']);
    await renderSection(b1, { taskId: 'b', seq: 1, prevOrder: ['a', 'b', 'd1', 'd2'], prevNextTaskId: 'a' });

    // Phase 1: 'b' stays in its original slot (index 1) while strikethrough sweeps & checkmark draws.
    expect(getOrder()).toEqual(['a', 'b', 'd1', 'd2']);
    expect(getEl('b').dataset.completionPhase).toBe('striking');
    expect(getEl('b').querySelector('[data-task-title]')?.className).toContain('ms-strike-sweep');
    expect(getEl('b').querySelector('svg path')?.getAttribute('class')).toContain('animate-draw');

    // Phase 2: after STRIKE_DURATION_MS, 'b' moves to the very end after d1 & d2 with ease-out FLIP.
    await act(async () => {
      vi.advanceTimersByTime(STRIKE_DURATION_MS);
    });
    expect(getOrder()).toEqual(['a', 'd1', 'd2', 'b']);
    expect(getEl('b').dataset.completionPhase).toBe('moving');
    expect(getEl('b').querySelector('[data-task-title]')?.className).toContain('ms-strike-held');
    expect(getEl('b').style.transition).toContain('var(--ease-out-quint)');

    // After MOVE_DURATION_MS + settle buffer, inline styles clear & static line-through renders.
    await act(async () => {
      vi.advanceTimersByTime(MOVE_DURATION_MS + 40);
    });
    expect(getEl('b').dataset.completionPhase).toBe('idle');
    expect(getEl('b').style.transform).toBe('');
    expect(getEl('b').querySelector('[data-task-title]')?.className).toContain('line-through');

    // Complete 'a' next -> moves after 'b' at the very end.
    const b2 = mkBatch(
      [{ ...tA, done: true, doneOrder: 4 }, { ...tB, done: true, doneOrder: 3 }, tDone1, tDone2],
      [],
    );
    await renderSection(b2, { taskId: 'a', seq: 2, prevOrder: ['a', 'd1', 'd2', 'b'], prevNextTaskId: 'a' });
    expect(getOrder()).toEqual(['a', 'd1', 'd2', 'b']);
    expect(getEl('a').dataset.completionPhase).toBe('striking');
    await act(async () => {
      vi.advanceTimersByTime(STRIKE_DURATION_MS);
    });
    expect(getOrder()).toEqual(['d1', 'd2', 'b', 'a']);
    expect(getEl('a').dataset.completionPhase).toBe('moving');
    await act(async () => {
      vi.advanceTimersByTime(MOVE_DURATION_MS + 40);
    });
    expect(getEl('a').dataset.completionPhase).toBe('idle');

    // Already-last item: plays strikethrough only, never enters 'moving'.
    const tOnly1 = mkTask('x1', '前置未完成');
    const tOnly2 = mkTask('x2', '末尾未完成');
    await renderSection(mkBatch([tOnly1, tOnly2], ['x1', 'x2']));
    await renderSection(
      mkBatch([tOnly1, { ...tOnly2, done: true, doneOrder: 1 }], ['x1']),
      { taskId: 'x2', seq: 3, prevOrder: ['x1', 'x2'], prevNextTaskId: 'x1' },
    );
    expect(getOrder()).toEqual(['x1', 'x2']);
    expect(getEl('x2').dataset.completionPhase).toBe('striking');
    await act(async () => {
      vi.advanceTimersByTime(STRIKE_DURATION_MS);
    });
    expect(getOrder()).toEqual(['x1', 'x2']);
    expect(getEl('x2').dataset.completionPhase).toBe('idle');

    // Deleting a task or switching project/date mid-animation cleans up cleanly.
    const tDel1 = mkTask('del1', '待删 1');
    const tDel2 = mkTask('del2', '待删 2');
    await renderSection(mkBatch([tDel1, tDel2], ['del1', 'del2']));
    await renderSection(
      mkBatch([{ ...tDel1, done: true, doneOrder: 1 }, tDel2], ['del2']),
      { taskId: 'del1', seq: 4, prevOrder: ['del1', 'del2'], prevNextTaskId: 'del1' },
    );
    expect(getEl('del1').dataset.completionPhase).toBe('striking');
    await renderSection(mkBatch([tDel2], ['del2']));
    expect(getOrder()).toEqual(['del2']);

    // Reduced motion: jumps straight to final position with static line-through, skipping sweep & FLIP.
    reducedMotion = true;
    const tM1 = mkTask('m1', '减少动效 1');
    const tM2 = mkTask('m2', '减少动效 2');
    await renderSection(mkBatch([tM1, tM2], ['m1', 'm2']));
    await renderSection(
      mkBatch([{ ...tM1, done: true, doneOrder: 1 }, tM2], ['m2']),
      { taskId: 'm1', seq: 5, prevOrder: ['m1', 'm2'], prevNextTaskId: 'm1' },
    );
    expect(getOrder()).toEqual(['m2', 'm1']);
    expect(getEl('m1').dataset.completionPhase).toBe('idle');
    expect(getEl('m1').querySelector('[data-task-title]')?.className).toContain('line-through');
    expect(getEl('m1').querySelector('[data-task-title]')?.className).not.toContain('ms-strike-sweep');
  } finally {
    HTMLElement.prototype.getBoundingClientRect = origRect;
    vi.useRealTimers();
  }
});

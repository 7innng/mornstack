// @vitest-environment jsdom
import React, { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { App } from '../src/App';
import { MOVE_DURATION_MS, STRIKE_DURATION_MS } from '../src/components/PlanSection';
import { api } from '../src/lib/api';
import type { Batch, PlanTask } from '../src/types';

vi.mock('../src/lib/api', () => ({
  api: {
    getDateContext: vi.fn(),
    listProjects: vi.fn(),
    getSettings: vi.fn(),
    getQueueSnapshot: vi.fn(),
    listNeedsConfirmationTodos: vi.fn(),
    listActiveRuns: vi.fn(),
    listTodosByDate: vi.fn(),
    listBatchesByDate: vi.fn(),
    getProjectProfile: vi.fn(),
    setTaskDone: vi.fn(),
    saveWindowState: vi.fn(async () => {}),
  },
  subscribeEvents: vi.fn(() => () => {}),
}));

function makeTask(id: string, title: string, extra: Partial<PlanTask> = {}): PlanTask {
  return {
    id,
    title,
    prompt: `执行 ${title}`,
    sourceIds: [],
    imageIds: [],
    dependencyIds: [],
    evidence: [],
    blocked: false,
    done: false,
    ...extra,
  };
}

let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let reducedMotion = false;
const origRect = HTMLElement.prototype.getBoundingClientRect;

beforeEach(() => {
  reducedMotion = false;
  vi.clearAllMocks();
  vi.useFakeTimers();
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} });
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
  HTMLElement.prototype.getBoundingClientRect = function () {
    const li = this.closest?.('li[data-task-id]');
    if (li === this && this.parentElement) {
      const idx = Array.from(this.parentElement.children).indexOf(this);
      const top = idx * 80;
      return { top, bottom: top + 64, left: 0, right: 400, width: 400, height: 64, x: 0, y: top, toJSON: () => ({}) };
    }
    return origRect.call(this);
  };
  host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
});

afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  HTMLElement.prototype.getBoundingClientRect = origRect;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function setupBootstrap(tasks: PlanTask[]) {
  const batch: Batch = {
    runId: 'run-init',
    projectId: 'p1',
    targetDate: '2026-12-01',
    inputRevision: 1,
    currentInputRevision: 1,
    createdAt: '2026-12-01T00:00:00Z',
    sourceImages: [],
    readyTaskIds: tasks.filter((t) => !t.done && !t.blocked).map((t) => t.id),
    plan: { projectSummary: '测试', tasks, questions: [], dispositions: [] },
  };
  vi.mocked(api.getDateContext).mockResolvedValue({ today: '2026-12-01', tomorrow: '2026-12-02' });
  vi.mocked(api.listProjects).mockResolvedValue([{ id: 'p1', name: 'Demo', path: '/tmp/demo', createdAt: '' }]);
  vi.mocked(api.getSettings).mockResolvedValue({
    connectionMode: 'direct', model: '', baseUrl: '', hasApiKey: false, contextWindow: 0,
    proxyMode: 'off', proxyUrl: '', codexPath: '', consentGranted: true,
    nightlyEnabled: false, nightlyTime: '23:00', autoRouteEnabled: true, autoPlanTodayEnabled: false,
  });
  vi.mocked(api.getQueueSnapshot).mockResolvedValue({ active: null, items: [] });
  vi.mocked(api.listNeedsConfirmationTodos).mockResolvedValue([]);
  vi.mocked(api.listActiveRuns).mockResolvedValue([]);
  vi.mocked(api.listTodosByDate).mockResolvedValue([]);
  vi.mocked(api.listBatchesByDate).mockResolvedValue([batch]);
  vi.mocked(api.getProjectProfile).mockRejectedValue(new Error('none'));
}

test('App guards duplicate SetTaskDone, keeps failed/blocked task in place, and drives strike-then-move from returned Task', async () => {
  const r1 = makeTask('r1', '第一个待办任务');
  const r2 = makeTask('r2', '第二个待办任务');
  const blk = makeTask('blk', '被阻塞的任务', { blocked: true });
  const done1 = makeTask('d1', '已有完成项', { done: true, doneOrder: 1 });
  setupBootstrap([r1, r2, blk, done1]);

  let resolveR2!: (t: PlanTask) => void;
  vi.mocked(api.setTaskDone).mockImplementation((id, done) => {
    if (id === 'blk') {
      return Promise.reject({ code: 'conflict', message: 'A blocked task cannot be marked done.' });
    }
    if (id === 'r2') {
      return new Promise<PlanTask>((resolve) => {
        resolveR2 = resolve;
      });
    }
    return Promise.resolve({ ...r1, done, doneOrder: done ? 3 : undefined });
  });

  await act(async () => {
    root.render(<App />);
  });
  await act(async () => {
    await Promise.resolve();
  });

  const order = () =>
    Array.from(host.querySelectorAll<HTMLLIElement>('li[data-task-id]')).map((el) => el.dataset.taskId!);
  const checkbox = (id: string) =>
    host.querySelector<HTMLButtonElement>(`li[data-task-id="${id}"] button[role="checkbox"]`)!;

  expect(order()).toEqual(['r1', 'r2', 'blk', 'd1']);

  // 1. Failure on blocked task: stays in place with error toast, never animates.
  await act(async () => {
    checkbox('blk').click();
  });
  expect(order()).toEqual(['r1', 'r2', 'blk', 'd1']);
  expect(host.querySelector('li[data-task-id="blk"]')?.getAttribute('data-completion-phase')).toBe('idle');
  expect(checkbox('blk').getAttribute('aria-checked')).toBe('false');

  // 2. Duplicate clicks while r2 save is in-flight: only one backend call fires and card does not move prematurely.
  await act(async () => {
    checkbox('r2').click();
    checkbox('r2').click();
  });
  expect(vi.mocked(api.setTaskDone).mock.calls.filter(([id]) => id === 'r2')).toHaveLength(1);
  expect(order()).toEqual(['r1', 'r2', 'blk', 'd1']);
  expect(host.querySelector('li[data-task-id="r2"]')?.getAttribute('data-completion-phase')).toBe('idle');

  // 3. Backend save resolves -> strikethrough plays in place first, then moves to end after d1.
  await act(async () => {
    resolveR2({ ...r2, done: true, doneOrder: 2 });
    await Promise.resolve();
  });
  expect(order()).toEqual(['r1', 'r2', 'blk', 'd1']);
  expect(host.querySelector('li[data-task-id="r2"]')?.getAttribute('data-completion-phase')).toBe('striking');
  expect(host.querySelector('li[data-task-id="r2"] [data-task-title]')?.className).toContain('ms-strike-sweep');

  await act(async () => {
    vi.advanceTimersByTime(STRIKE_DURATION_MS);
  });
  expect(order()).toEqual(['r1', 'blk', 'd1', 'r2']);
  expect(host.querySelector('li[data-task-id="r2"]')?.getAttribute('data-completion-phase')).toBe('moving');

  await act(async () => {
    vi.advanceTimersByTime(MOVE_DURATION_MS + 40);
  });
  expect(host.querySelector('li[data-task-id="r2"]')?.getAttribute('data-completion-phase')).toBe('idle');

  // 4. Reduced motion: completing r1 places it immediately at the end without sweeping/moving phases.
  reducedMotion = true;
  await act(async () => {
    checkbox('r1').click();
    await Promise.resolve();
  });
  expect(order()).toEqual(['blk', 'd1', 'r2', 'r1']);
  expect(host.querySelector('li[data-task-id="r1"]')?.getAttribute('data-completion-phase')).toBe('idle');
});

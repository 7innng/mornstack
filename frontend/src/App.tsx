import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from 'react';
import { ConsentQuickModal } from './components/ConsentQuickModal';
import { ImageLightbox } from './components/ImageLightbox';
import { InboxColumn, type InboxColumnHandle } from './components/InboxColumn';
import { ProjectModal } from './components/ProjectModal';
import { ProjectProfileModal } from './components/ProjectProfileModal';
import type { ClarifyPayload, CompletedTaskSignal } from './components/PlanSection';
import { SettingsModal } from './components/SettingsModal';
import { TodayColumn } from './components/TodayColumn';
import { Toast, type ToastState } from './components/Toast';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from './components/ui/alert-dialog';
import { api, subscribeEvents } from './lib/api';
import { localDateContext } from './lib/dates';
import { parseBackendError, type ErrorAction } from './lib/errors';
import { revealElement } from './lib/hooks';
import { clearThumbnailCache } from './lib/images';
import { deriveBatchView, type TaskRef } from './lib/plan';
import type {
  BackendError,
  Batch,
  DateContext,
  LoginStatus,
  MentionTaskOption,
  PendingImageDraft,
  PlanRun,
  PlanTask,
  ProgressEvent,
  Project,
  ProjectProfile,
  QueueSnapshot,
  Settings,
  TodoItem,
} from './types';

type ConsentTarget =
  | { kind: 'plans'; projectIds: string[]; date: string; includeCarried?: boolean }
  | { kind: 'profile'; projectId: string }
  | { kind: 'queueItem'; itemId: string }
  | { kind: 'retryRoute'; todoId: string }
  | { kind: 'compose'; action: 'ask' | 'adjust'; resolve: (allowed: boolean) => void };

interface DayData {
  date: string;
  todos: TodoItem[];
  batches: Batch[];
}

const runKey = (projectId: string, date: string) => `${projectId}::${date}`;

/** Run outcomes the user caused or that resolve themselves: no error card. */
const QUIET_CODES = new Set(['canceled', 'superseded']);

function omitKey<T>(record: Record<string, T>, key: string): Record<string, T> {
  if (!(key in record)) return record;
  const copy = { ...record };
  delete copy[key];
  return copy;
}

function omitKeyIf<T>(record: Record<string, T>, key: string, match: (value: T) => boolean): Record<string, T> {
  if (!(key in record) || !match(record[key])) return record;
  const copy = { ...record };
  delete copy[key];
  return copy;
}

function replaceBatch(data: DayData, updated: Batch): DayData {
  if (data.date !== updated.targetDate) return data;
  if (!data.batches.some((b) => b.projectId === updated.projectId)) return data;
  if (
    updated.runId.startsWith('carried:') &&
    (updated.plan.tasks?.length ?? 0) === 0 &&
    (updated.plan.questions?.length ?? 0) === 0
  ) {
    return {
      ...data,
      batches: data.batches.filter((b) => b.projectId !== updated.projectId),
    };
  }
  return {
    ...data,
    batches: data.batches.map((b) => (b.projectId === updated.projectId ? updated : b)),
  };
}

function mergeTaskInDayData(data: DayData, updated: PlanTask): DayData {
  let changed = false;
  const batches = data.batches.map((b) => {
    if (!b.plan.tasks?.some((t) => t.id === updated.id)) return b;
    changed = true;
    return {
      ...b,
      plan: {
        ...b.plan,
        tasks: b.plan.tasks.map((t) => (t.id === updated.id ? { ...t, ...updated } : t)),
      },
    };
  });
  return changed ? { ...data, batches } : data;
}

export function App() {
  const [dates, setDates] = useState<DateContext>(localDateContext);
  const [focusDate, setFocusDate] = useState(() => localDateContext().today);
  const [scopeId, setScopeId] = useState<string | null>(null);
  const [projects, setProjects] = useState<Project[]>([]);
  const [profiles, setProfiles] = useState<Record<string, ProjectProfile>>({});
  const [settings, setSettings] = useState<Settings | null>(null);
  const [loginStatus, setLoginStatus] = useState<LoginStatus | null>(null);

  // Single unified data snapshot for the currently viewed date (left = plan, right = materials).
  const [dayData, setDayData] = useState<DayData>(() => ({ date: localDateContext().today, todos: [], batches: [] }));
  const [needsConfirm, setNeedsConfirm] = useState<TodoItem[]>([]);
  const [queue, setQueue] = useState<QueueSnapshot>({ active: null, items: [] });

  // Keyed by `${projectId}::${targetDate}`
  const [activeRuns, setActiveRuns] = useState<Record<string, PlanRun>>({});
  const [progressByKey, setProgressByKey] = useState<Record<string, ProgressEvent>>({});
  const [errorByKey, setErrorByKey] = useState<Record<string, BackendError>>({});
  const [completedSignalByKey, setCompletedSignalByKey] = useState<Record<string, CompletedTaskSignal>>({});
  const [savingTaskIds, setSavingTaskIds] = useState<ReadonlySet<string>>(() => new Set());
  const savingTaskIdsRef = useRef<Set<string>>(new Set());
  const completionSeqRef = useRef(0);
  const [freshRunIds, setFreshRunIds] = useState<ReadonlySet<string>>(() => new Set());
  const [freshTodoIds, setFreshTodoIds] = useState<ReadonlySet<string>>(() => new Set());
  const [selectedTaskIds, setSelectedTaskIds] = useState<string[]>([]);
  const [askingTask, setAskingTask] = useState(false);
  const inboxRef = useRef<InboxColumnHandle | null>(null);
  const pendingRevealTaskRef = useRef<{ taskId: string; date: string } | null>(null);

  // Dialogs keep their payload while animating closed.
  const [projectDialog, setProjectDialog] = useState<{ open: boolean; editing: Project | null }>({ open: false, editing: null });
  const [profileDialog, setProfileDialog] = useState<{ open: boolean; project: Project | null }>({ open: false, project: null });
  const [deleteDialog, setDeleteDialog] = useState<{ open: boolean; project: Project | null }>({ open: false, project: null });
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [consent, setConsent] = useState<{ open: boolean; target: ConsentTarget | null }>({
    open: false,
    target: null,
  });
  const [lightbox, setLightbox] = useState<{ open: boolean; src: string | null; caption?: string }>({
    open: false,
    src: null,
  });
  const [toast, setToast] = useState<ToastState | null>(null);
  const [toastVisible, setToastVisible] = useState(false);
  const toastTimer = useRef<number | null>(null);

  const viewRef = useRef({ focusDate, scopeId });
  const dayDataRef = useRef(dayData);
  const datesRef = useRef(dates);
  const projectsRef = useRef(projects);
  const settingsRef = useRef(settings);
  const activeRunsRef = useRef(activeRuns);
  useLayoutEffect(() => {
    viewRef.current = { focusDate, scopeId };
    dayDataRef.current = dayData;
    datesRef.current = dates;
    projectsRef.current = projects;
    settingsRef.current = settings;
    activeRunsRef.current = activeRuns;
  });

  const showToast = useCallback((message: string, tone: ToastState['tone'] = 'info') => {
    setToast({ id: Date.now(), message, tone });
    setToastVisible(true);
    if (toastTimer.current) window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToastVisible(false), 2600);
  }, []);

  const markFresh = useCallback(
    (setter: Dispatch<SetStateAction<ReadonlySet<string>>>, id: string, ttl: number) => {
      setter((prev) => new Set(prev).add(id));
      window.setTimeout(
        () =>
          setter((prev) => {
            const next = new Set(prev);
            next.delete(id);
            return next;
          }),
        ttl,
      );
    },
    [],
  );

  // ─── Data loading ───

  const loadDay = useCallback(async (date: string): Promise<DayData> => {
    const [todos, batches] = await Promise.all([api.listTodosByDate(date, ''), api.listBatchesByDate(date)]);
    return { date, todos, batches };
  }, []);

  const refreshDay = useCallback(async () => {
    const date = viewRef.current.focusDate;
    try {
      const data = await loadDay(date);
      if (viewRef.current.focusDate === date) setDayData(data);
    } catch (err) {
      showToast(parseBackendError(err).message, 'error');
    }
  }, [loadDay, showToast]);

  const refreshNeedsConfirm = useCallback(async () => {
    try {
      setNeedsConfirm(await api.listNeedsConfirmationTodos());
    } catch {
      // Transient; the next refresh will catch up.
    }
  }, []);

  const refreshQueue = useCallback(async () => {
    try {
      setQueue(await api.getQueueSnapshot());
    } catch {
      // Transient; events will resync.
    }
  }, []);

  const refreshAll = useCallback(async () => {
    await Promise.all([refreshDay(), refreshNeedsConfirm()]);
  }, [refreshDay, refreshNeedsConfirm]);

  const refreshTimer = useRef<number | null>(null);
  const scheduleRefresh = useCallback(() => {
    if (refreshTimer.current) window.clearTimeout(refreshTimer.current);
    refreshTimer.current = window.setTimeout(() => {
      refreshTimer.current = null;
      void refreshAll();
    }, 80);
  }, [refreshAll]);

  useEffect(() => {
    void refreshDay();
  }, [focusDate, refreshDay]);

  const loadProfiles = useCallback(async (list: Project[]) => {
    const entries = await Promise.all(
      list.map(async (p) => {
        try {
          return [p.id, await api.getProjectProfile(p.id)] as const;
        } catch {
          return null;
        }
      }),
    );
    setProfiles((prev) => {
      const next = { ...prev };
      for (const e of entries) if (e) next[e[0]] = e[1];
      return next;
    });
  }, []);

  const restoreActiveRuns = useCallback(async () => {
    const runs = await api.listActiveRuns().catch(() => [] as PlanRun[]);
    const live: Record<string, PlanRun> = {};
    for (const run of runs) {
      if (run.state === 'queued' || run.state === 'running') live[runKey(run.projectId, run.targetDate)] = run;
    }
    if (Object.keys(live).length > 0) setActiveRuns((prev) => ({ ...live, ...prev }));
  }, []);

  // ─── Backend events (subscribe before bootstrap) ───

  useEffect(
    () =>
      subscribeEvents({
        onProgress: (ev) => {
          const key = runKey(ev.projectId, ev.targetDate);
          const state = ev.stage === 'queued' ? 'queued' : 'running';
          setProgressByKey((prev) => ({ ...prev, [key]: ev }));
          setActiveRuns((prev) => {
            const existing = prev[key];
            if (existing && existing.id === ev.runId) {
              return { ...prev, [key]: { ...existing, state, elapsedMs: ev.elapsedMs, usage: ev.usage } };
            }
            return {
              ...prev,
              [key]: {
                id: ev.runId,
                projectId: ev.projectId,
                targetDate: ev.targetDate,
                inputRevision: 0,
                state,
                trigger: 'manual',
                createdAt: new Date().toISOString(),
                elapsedMs: ev.elapsedMs,
                usage: ev.usage,
              },
            };
          });
        },
        onCompleted: ({ run, batch }) => {
          const key = runKey(run.projectId, run.targetDate);
          setActiveRuns((prev) => omitKeyIf(prev, key, (r) => r.id === run.id));
          setProgressByKey((prev) => omitKeyIf(prev, key, (p) => p.runId === run.id));
          setErrorByKey((prev) => omitKey(prev, key));
          setCompletedSignalByKey((prev) => omitKey(prev, key));
          setDayData((d) =>
            d.date === batch.targetDate
              ? { ...d, batches: [...d.batches.filter((b) => b.projectId !== batch.projectId), batch] }
              : d,
          );
          markFresh(setFreshRunIds, batch.runId, 2400);
          const name = projectsRef.current.find((p) => p.id === run.projectId)?.name ?? '计划';
          showToast(`${name} 计划已更新`, 'success');
          scheduleRefresh();
        },
        onPlanUpdated: (batch) => {
          setDayData((d) =>
            d.date === batch.targetDate
              ? { ...d, batches: [...d.batches.filter((b) => b.projectId !== batch.projectId), batch] }
              : d,
          );
        },
        onProjectUpdated: (project) => {
          setProjects((prev) => prev.map((p) => (p.id === project.id ? project : p)));
          setProfileDialog((prev) =>
            prev.project?.id === project.id ? { ...prev, project } : prev,
          );
        },
        onFailed: (run) => {
          const key = runKey(run.projectId, run.targetDate);
          setActiveRuns((prev) => omitKeyIf(prev, key, (r) => r.id === run.id));
          setProgressByKey((prev) => omitKeyIf(prev, key, (p) => p.runId === run.id));
          if (run.error && !QUIET_CODES.has(run.error.code)) {
            setErrorByKey((prev) => ({ ...prev, [key]: run.error! }));
          } else if (run.error?.code === 'canceled') {
            showToast('已取消规划');
          } else if (run.error?.code === 'superseded' && run.trigger === 'manual') {
            const detail = run.error.message && /[\u4e00-\u9fa5]/.test(run.error.message)
              ? run.error.message
              : '规划期间内容已变化，当前任务已保留';
            showToast(detail);
          }
        },
        onLoginStatus: setLoginStatus,
        onProjectProfile: ({ projectId, profile }) => setProfiles((prev) => ({ ...prev, [projectId]: profile })),
        onTodoRouted: () => scheduleRefresh(),
        onTodoCreated: (created) => {
          markFresh(setFreshTodoIds, created.id, 1600);
          scheduleRefresh();
        },
        onQueueUpdated: (snapshot) => setQueue(snapshot),
      }),
    [markFresh, scheduleRefresh, showToast],
  );

  // ─── Bootstrap ───

  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const [d, list, cfg] = await Promise.all([api.getDateContext(), api.listProjects(), api.getSettings()]);
        if (!alive) return;
        setDates(d);
        setFocusDate(d.today);
        setProjects(list);
        setSettings(cfg);
        void loadProfiles(list);
        void restoreActiveRuns();
        void refreshNeedsConfirm();
        void refreshQueue();
      } catch (err) {
        if (alive) showToast(parseBackendError(err).message, 'error');
      }
    })();
    return () => {
      alive = false;
    };
  }, [loadProfiles, restoreActiveRuns, refreshNeedsConfirm, refreshQueue, showToast]);

  // Midnight rollover: keep "today" pinned to the real today.
  useEffect(() => {
    const timer = window.setInterval(() => {
      void api
        .getDateContext()
        .then((d) => {
          const prev = datesRef.current;
          if (d.today === prev.today && d.tomorrow === prev.tomorrow) return;
          setDates(d);
          setFocusDate((f) => (f === prev.today ? d.today : f));
        })
        .catch(() => {});
    }, 60_000);
    return () => window.clearInterval(timer);
  }, []);

  // Release thumbnail memory when the window hides to the menu bar, and persist window geometry.
  useEffect(() => {
    let timer: number | undefined;
    const scheduleSave = (ms: number) => {
      if (timer !== undefined) window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        timer = undefined;
        void api.saveWindowState().catch(() => {});
      }, ms);
    };
    const onResize = () => scheduleSave(350);
    const onBlur = () => scheduleSave(150);
    const onVisibility = () => {
      if (document.hidden) {
        clearThumbnailCache();
        void api.saveWindowState().catch(() => {});
      }
    };
    window.addEventListener('resize', onResize);
    window.addEventListener('blur', onBlur);
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      if (timer !== undefined) window.clearTimeout(timer);
      window.removeEventListener('resize', onResize);
      window.removeEventListener('blur', onBlur);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, []);

  // ⌘, opens settings.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey && e.key === ',') {
        e.preventDefault();
        setSettingsOpen(true);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  // ─── Planning & Queue ───

  const triggerRun = useCallback(
    async (projectId: string, date: string, includeCarried = false): Promise<'ok' | 'consent' | 'error'> => {
      const key = runKey(projectId, date);
      setErrorByKey((prev) => omitKey(prev, key));
      try {
        const run = includeCarried
          ? await api.replanBatch(projectId, date, true)
          : await api.runBatchPlan(projectId, date);
        if (run.state === 'queued' || run.state === 'running') {
          setActiveRuns((prev) => ({ ...prev, [key]: run }));
        } else if (run.state === 'succeeded') {
          scheduleRefresh();
          showToast('已是最新计划');
        } else if (run.error && !QUIET_CODES.has(run.error.code)) {
          setErrorByKey((prev) => ({ ...prev, [key]: run.error! }));
        }
        return 'ok';
      } catch (err) {
        const parsed = parseBackendError(err);
        if (parsed.code === 'consent_required') return 'consent';
        setErrorByKey((prev) => ({ ...prev, [key]: parsed }));
        return 'error';
      }
    },
    [scheduleRefresh, showToast],
  );

  const runPlans = useCallback(
    async (projectIds: string[], date: string, includeCarried = false) => {
      if (projectIds.length === 0) return;
      if (!settingsRef.current?.consentGranted) {
        setConsent({ open: true, target: { kind: 'plans', projectIds, date, includeCarried } });
        return;
      }
      for (const pid of projectIds) {
        if ((await triggerRun(pid, date, includeCarried)) === 'consent') {
          setConsent({ open: true, target: { kind: 'plans', projectIds, date, includeCarried } });
          return;
        }
      }
    },
    [triggerRun],
  );

  const runQueueItemNow = useCallback(
    async (itemId: string) => {
      try {
        const snap = await api.runQueueItemNow(itemId);
        setQueue(snap);
        const todayDelayProjectId = itemId.startsWith('today_delay:')
          ? itemId.slice('today_delay:'.length)
          : itemId.startsWith('today:')
            ? itemId.slice('today:'.length)
            : '';
        const startedThisItem =
          !snap.active ||
          snap.active.id === itemId ||
          (Boolean(todayDelayProjectId) &&
            snap.active.kind === 'plan' &&
            snap.active.projectId === todayDelayProjectId);
        showToast(startedThisItem ? '已开始执行' : '已置顶，下一个执行', 'success');
      } catch (err) {
        const parsed = parseBackendError(err);
        if (parsed.code === 'consent_required') {
          setConsent({ open: true, target: { kind: 'queueItem', itemId } });
          return;
        }
        showToast(parsed.message, 'error');
      }
    },
    [showToast],
  );

  const cancelQueueItem = useCallback(
    async (itemId: string) => {
      try {
        const snap = await api.cancelQueueItem(itemId);
        setQueue(snap);
        showToast('已停止');
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
      }
    },
    [showToast],
  );

  const requestConsentAndRefreshProfile = useCallback((projectId: string) => {
    setConsent({ open: true, target: { kind: 'profile', projectId } });
  }, []);

  const authorizeTaskAction = useCallback((action: 'ask' | 'adjust') => {
    if (settingsRef.current?.consentGranted) return Promise.resolve(true);
    return new Promise<boolean>((resolve) => {
      setConsent({ open: true, target: { kind: 'compose', action, resolve } });
    });
  }, []);

  const closeConsent = () => {
    if (consent.target?.kind === 'compose') consent.target.resolve(false);
    setConsent((c) => ({ ...c, open: false }));
  };

  const confirmConsentAndRun = async () => {
    const current = settingsRef.current;
    const target = consent.target;
    if (!current || !target) return;
    try {
      const saved = await api.updateSettings({ ...current, consentGranted: true, confirmDataTransfer: true });
      setSettings(saved);
      settingsRef.current = saved;
      setConsent((c) => ({ ...c, open: false }));
      if (target.kind === 'compose') {
        target.resolve(true);
      } else if (target.kind === 'plans') {
        for (const pid of target.projectIds) await triggerRun(pid, target.date, Boolean(target.includeCarried));
      } else if (target.kind === 'profile') {
        const snap = await api.runQueueItemNow(`profile:${target.projectId}`);
        setQueue(snap);
        showToast('已授权并开始分析', 'success');
      } else if (target.kind === 'queueItem') {
        const snap = await api.runQueueItemNow(target.itemId);
        setQueue(snap);
        showToast('已授权并开始执行', 'success');
      } else if (target.kind === 'retryRoute') {
        await api.retryRouteTodo(target.todoId);
        await refreshAll();
        showToast('已重新识别项目', 'success');
      }
    } catch (err) {
      if (target.kind === 'compose') target.resolve(false);
      setConsent((c) => ({ ...c, open: false }));
      showToast(parseBackendError(err).message, 'error');
    }
  };

  const cancelRun = useCallback(
    async (runId: string) => {
      try {
        await api.cancelRun(runId);
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
      }
    },
    [showToast],
  );

  const dismissError = useCallback((key: string) => setErrorByKey((prev) => omitKey(prev, key)), []);

  const handleErrorAction = useCallback((action: ErrorAction, projectId: string, date: string) => {
    if (action === 'consent') setConsent({ open: true, target: { kind: 'plans', projectIds: [projectId], date } });
    else setSettingsOpen(true);
  }, []);

  // ─── Tasks ───

  const toggleTaskDone = useCallback(
    async (taskId: string, done: boolean) => {
      if (savingTaskIdsRef.current.has(taskId)) return;
      savingTaskIdsRef.current.add(taskId);
      setSavingTaskIds(new Set(savingTaskIdsRef.current));
      try {
        const beforeBatch = dayDataRef.current.batches.find((b) =>
          b.plan.tasks?.some((t) => t.id === taskId),
        );
        const wasDone = Boolean(beforeBatch?.plan.tasks?.find((t) => t.id === taskId)?.done);
        const saved = await api.setTaskDone(taskId, done);

        const currentBatch = dayDataRef.current.batches.find((b) =>
          b.plan.tasks?.some((t) => t.id === saved.id),
        );
        const currentView = currentBatch ? deriveBatchView(currentBatch) : null;
        if (saved.done && !wasDone && currentBatch && currentView) {
          const seq = ++completionSeqRef.current;
          const key = runKey(currentBatch.projectId, currentBatch.targetDate);
          setCompletedSignalByKey((prev) => ({
            ...prev,
            [key]: {
              taskId: saved.id,
              seq,
              prevOrder: currentView.tasks.map((t) => t.id),
              prevNextTaskId: currentView.nextTaskId,
            },
          }));
        }
        setDayData((d) => mergeTaskInDayData(d, saved));
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
      } finally {
        savingTaskIdsRef.current.delete(taskId);
        setSavingTaskIds(new Set(savingTaskIdsRef.current));
      }
    },
    [showToast],
  );

  const deferTask = useCallback(
    async (taskId: string, target: 'today' | 'tomorrow') => {
      try {
        const beforeBatch = dayDataRef.current.batches.find((b) => b.plan.tasks?.some((t) => t.id === taskId));
        const beforeCount = beforeBatch?.plan.tasks?.length ?? 0;
        const updated = await api.deferTaskToPlan(taskId, { targetDate: '', dateChoice: target });
        setDayData((d) => replaceBatch(d, updated));
        const moved = Math.max(1, beforeCount - (updated.plan.tasks?.length ?? 0));
        if (target === 'today') {
          showToast(moved > 1 ? `已移回 ${moved} 项关联任务至今日计划` : '已移回今日计划', 'success');
        } else {
          showToast(moved > 1 ? `已顺延 ${moved} 项关联任务至明日计划` : '已顺延至明日计划', 'success');
        }
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
      }
    },
    [showToast],
  );

  const deleteTask = useCallback(
    async (taskId: string): Promise<boolean> => {
      try {
        const updated = await api.deleteTask(taskId);
        setDayData((d) => replaceBatch(d, updated));
        showToast('已删除任务');
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      }
    },
    [showToast],
  );

  const dismissQuestion = useCallback(
    async (questionId: string): Promise<boolean> => {
      try {
        const updated = await api.dismissQuestion(questionId);
        setDayData((d) => replaceBatch(d, updated));
        showToast('已移除待澄清问题');
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      }
    },
    [showToast],
  );

  const clarifyQuestion = useCallback(
    async ({ projectId, date, question, carriedTask, answer, drafts, replan, rememberRule }: ClarifyPayload): Promise<boolean> => {
      const isTaskAttached = Boolean(carriedTask) || (question.blockedTaskIds?.length ?? 0) > 0;
      try {
        const updated = await api.answerQuestion(question.id, {
          answer: answer.trim() || '见补充截图',
          images: drafts.map((draft) => draft.input),
          rememberRule: Boolean(rememberRule),
        });
        setDayData((data) => replaceBatch(data, updated));
        if (rememberRule) {
          void api
            .getProjectProfile(projectId)
            .then((profile) => setProfiles((previous) => ({ ...previous, [projectId]: profile })))
            .catch(() => {});
        }
        if (replan && !isTaskAttached) {
          await runPlans([projectId], date);
        } else {
          showToast(rememberRule ? '已记入项目约定' : isTaskAttached ? '已写入任务' : '已补充澄清', 'success');
        }
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      }
    },
    [runPlans, showToast],
  );

  // ─── Materials ───

  const capture = useCallback(
    async ({ text, drafts }: { text: string; drafts: PendingImageDraft[] }) => {
      try {
        const created = await api.addTodo({
          projectId: viewRef.current.scopeId ?? '',
          targetDate: viewRef.current.focusDate,
          dateChoice: '',
          text,
          images: drafts.map((d) => d.input),
        });
        markFresh(setFreshTodoIds, created.id, 1600);
        await refreshAll();
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      }
    },
    [markFresh, refreshAll, showToast],
  );

  // Build unfinished task options for @#n mention on the currently viewed date.
  const { mentionTasks, completedTaskNumbers } = useMemo(() => {
    const projectNameById = new Map(projects.map((p) => [p.id, p.name]));
    const options: MentionTaskOption[] = [];
    const doneNums = new Set<number>();
    const scopedBatches = scopeId ? dayData.batches.filter((b) => b.projectId === scopeId) : dayData.batches;
    for (const batch of scopedBatches) {
      const view = deriveBatchView(batch);
      const projectName = projectNameById.get(batch.projectId) ?? '项目';
      for (const task of view.tasks) {
        const num = view.numberById.get(task.id) ?? 1;
        if (task.done) {
          doneNums.add(num);
          continue;
        }
        options.push({
          id: task.id,
          number: num,
          title: task.title,
          projectId: batch.projectId,
          projectName,
          blocked: task.blocked,
        });
      }
    }
    return { mentionTasks: options, completedTaskNumbers: doneNums };
  }, [dayData.batches, projects, scopeId]);

  const selectedTasks = useMemo(() => {
    if (selectedTaskIds.length === 0) return [];
    const byId = new Map(mentionTasks.map((t) => [t.id, t]));
    return selectedTaskIds.map((id) => byId.get(id)).filter((t): t is MentionTaskOption => Boolean(t));
  }, [mentionTasks, selectedTaskIds]);

  useEffect(() => {
    setSelectedTaskIds([]);
  }, [focusDate]);

  useEffect(() => {
    setCompletedSignalByKey({});
  }, [focusDate, scopeId]);

  const targetTaskForCompose = useCallback(
    (taskId: string, prefill?: string) => {
      const target = mentionTasks.find((t) => t.id === taskId);
      if (!target) {
        showToast('仅支持对未完成任务进行问答或调整', 'error');
        return;
      }
      setSelectedTaskIds((prev) => {
        if (prefill) return [taskId];
        const sameProj = prev.filter((id) => {
          const item = mentionTasks.find((m) => m.id === id);
          return item && item.projectId === target.projectId;
        });
        return sameProj.includes(taskId) ? sameProj : [...sameProj, taskId];
      });
      inboxRef.current?.focusComposer(prefill);
    },
    [mentionTasks, showToast],
  );

  const askTargetedTasks = useCallback(
    async ({
      projectId,
      taskIds,
      question,
      drafts,
    }: {
      projectId: string;
      taskIds: string[];
      question: string;
      drafts: PendingImageDraft[];
    }) => {
      const date = viewRef.current.focusDate;
      if (!(await authorizeTaskAction('ask'))) return false;
      setAskingTask(true);
      try {
        const updated = await api.askTaskQuestion({
          projectId,
          targetDate: date,
          targetTaskIds: taskIds,
          question,
          images: drafts.map((d) => d.input),
        });
        setDayData((d) => replaceBatch(d, updated));
        if (taskIds[0]) {
          window.requestAnimationFrame(() => revealElement(`task-${taskIds[0]}`));
        }
        showToast('已结合代码库完成问答', 'success');
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      } finally {
        setAskingTask(false);
      }
    },
    [authorizeTaskAction, showToast],
  );

  const adjustTargetedTasks = useCallback(
    async ({
      projectId,
      taskIds,
      text,
      drafts,
    }: {
      projectId: string;
      taskIds: string[];
      text: string;
      drafts: PendingImageDraft[];
    }) => {
      const date = viewRef.current.focusDate;
      if (!(await authorizeTaskAction('adjust'))) return false;
      const key = runKey(projectId, date);
      setErrorByKey((prev) => omitKey(prev, key));
      try {
        const res = await api.adjustTasks({
          projectId,
          targetDate: date,
          dateChoice: '',
          text,
          images: drafts.map((d) => d.input),
          targetTaskIds: taskIds,
        });
        markFresh(setFreshTodoIds, res.todo.id, 1600);
        if (res.run.state === 'queued' || res.run.state === 'running') {
          setActiveRuns((prev) => ({ ...prev, [key]: res.run }));
        }
        await refreshAll();
        showToast('已提交调整，正在重新生成目标及关联未完成任务', 'success');
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      }
    },
    [authorizeTaskAction, markFresh, refreshAll, showToast],
  );

  const mutate = useCallback(
    async (action: () => Promise<unknown>, success?: string) => {
      try {
        await action();
        await refreshAll();
        if (success) showToast(success, 'success');
        return true;
      } catch (err) {
        showToast(parseBackendError(err).message, 'error');
        return false;
      }
    },
    [refreshAll, showToast],
  );

  const materialHandlers = useMemo(
    () => ({
      onUpdate: (todoId: string, text: string, retainedImageIds: string[], drafts: PendingImageDraft[]) =>
        mutate(() => api.updateTodo(todoId, { text, retainedImageIds, images: drafts.map((d) => d.input) }), '已保存'),
      onDelete: (todoId: string) => mutate(() => api.deleteTodo(todoId)),
      onMove: (todoId: string, choice: 'today' | 'tomorrow') =>
        mutate(
          () => api.moveTodoDate(todoId, { targetDate: '', dateChoice: choice }),
          choice === 'today' ? '已移至今日素材' : '已移至明日素材',
        ),
      onAssign: (todoId: string, projectId: string, aliasHint = '') => {
        const name = projectsRef.current.find((p) => p.id === projectId)?.name;
        return mutate(() => api.assignTodoProject(todoId, projectId, aliasHint), name ? `已归入 ${name}` : '已归类');
      },
      onRetryRoute: async (todoId: string) => {
        if (!settingsRef.current?.consentGranted && projectsRef.current.length >= 2) {
          setConsent({ open: true, target: { kind: 'retryRoute', todoId } });
          return;
        }
        await mutate(() => api.retryRouteTodo(todoId), '正在重新识别项目');
      },
    }),
    [mutate],
  );

  // ─── Navigation ───

  const changeFocusDate = useCallback((date: string) => {
    setFocusDate(date);
  }, []);

  const jumpToTask = useCallback(
    (ref: TaskRef) => {
      if (viewRef.current.scopeId && viewRef.current.scopeId !== ref.projectId) setScopeId(null);
      if (ref.date !== viewRef.current.focusDate) {
        pendingRevealTaskRef.current = { taskId: ref.taskId, date: ref.date };
        changeFocusDate(ref.date);
        return;
      }
      revealElement(`task-${ref.taskId}`);
    },
    [changeFocusDate],
  );

  useEffect(() => {
    const pending = pendingRevealTaskRef.current;
    if (!pending || dayData.date !== pending.date) return;
    pendingRevealTaskRef.current = null;
    window.requestAnimationFrame(() => revealElement(`task-${pending.taskId}`));
  }, [dayData]);

  const jumpToTodo = useCallback((todoId: string) => {
    revealElement(`inbox-todo-${todoId}`);
  }, []);

  const previewImage = useCallback((src: string, caption?: string) => setLightbox({ open: true, src, caption }), []);
  const warn = useCallback((message: string) => showToast(message, 'error'), [showToast]);

  // ─── Projects ───

  const confirmDeleteProject = async () => {
    const project = deleteDialog.project;
    if (!project) return;
    setDeleteDialog((d) => ({ ...d, open: false }));
    try {
      await api.deleteProject(project.id);
      setProjects((prev) => prev.filter((p) => p.id !== project.id));
      if (viewRef.current.scopeId === project.id) setScopeId(null);
      await refreshAll();
      showToast(`已移除 ${project.name}`, 'success');
    } catch (err) {
      showToast(parseBackendError(err).message, 'error');
    }
  };

  // Materials from OTHER dates that still need project confirmation.
  const bannerItems = useMemo(() => needsConfirm.filter((t) => t.targetDate !== dayData.date), [needsConfirm, dayData.date]);
  const captureDisabled =
    projectDialog.open || profileDialog.open || deleteDialog.open || settingsOpen || consent.open || lightbox.open;

  return (
    <div className="flex h-full w-full overflow-hidden bg-canvas text-ink">
      <TodayColumn
        dates={dates}
        focusDate={focusDate}
        dataDate={dayData.date}
        onFocusDateChange={changeFocusDate}
        scopeId={scopeId}
        onScopeChange={setScopeId}
        projects={projects}
        profiles={profiles}
        todos={dayData.todos}
        batches={dayData.batches}
        activeRuns={activeRuns}
        progressByKey={progressByKey}
        errorByKey={errorByKey}
        completedSignalByKey={completedSignalByKey}
        savingTaskIds={savingTaskIds}
        freshRunIds={freshRunIds}
        queue={queue}
        onRefreshQueue={() => void refreshQueue()}
        onRunQueueItemNow={runQueueItemNow}
        onCancelQueueItem={cancelQueueItem}
        needsConfirmCount={needsConfirm.length}
        onRunPlans={(ids, date, includeCarried) => void runPlans(ids, date, includeCarried)}
        onCancelRun={(id) => void cancelRun(id)}
        onDismissError={dismissError}
        onErrorAction={handleErrorAction}
        onToggleTaskDone={(id, done) => void toggleTaskDone(id, done)}
        onDeferTask={(id, target) => void deferTask(id, target)}
        onDeleteTask={deleteTask}
        onTargetTask={targetTaskForCompose}
        onClarifyQuestion={clarifyQuestion}
        onDismissQuestion={dismissQuestion}
        onJumpToTask={jumpToTask}
        onJumpToTodo={jumpToTodo}
        onPreviewImage={previewImage}
        onWarning={warn}
        onNewProject={() => setProjectDialog({ open: true, editing: null })}
        onEditProject={(p) => setProjectDialog({ open: true, editing: p })}
        onOpenProfile={(p) => {
          setProfileDialog({ open: true, project: p });
          void api
            .getProjectProfile(p.id)
            .then((prof) => setProfiles((prev) => ({ ...prev, [p.id]: prof })))
            .catch(() => {});
        }}
        onDeleteProject={(p) => setDeleteDialog({ open: true, project: p })}
      />

      <InboxColumn
        ref={inboxRef}
        dates={dates}
        date={dayData.date}
        scopeId={scopeId}
        todos={dayData.todos}
        batches={dayData.batches}
        projects={projects}
        settings={settings}
        needsConfirm={bannerItems}
        activeRuns={activeRuns}
        freshTodoIds={freshTodoIds}
        captureDisabled={captureDisabled}
        mentionTasks={mentionTasks}
        completedTaskNumbers={completedTaskNumbers}
        selectedTasks={selectedTasks}
        onSelectedTasksChange={(next) => setSelectedTaskIds(next.map((t) => t.id))}
        askingTask={askingTask}
        qaStatus={
          askingTask
            ? queue.active?.kind === 'task_qa'
              ? {
                  itemId: queue.active.id,
                  stage: queue.active.stage,
                  detail: queue.active.detail,
                  stepCount: queue.active.stepCount,
                  filesRead: queue.active.filesRead,
                }
              : queue.active
                ? { waitingForTitle: queue.active.title }
                : null
            : null
        }
        onCancelQA={(itemId) => void cancelQueueItem(itemId)}
        onCapture={capture}
        onAskTasks={askTargetedTasks}
        onAdjustTasks={adjustTargetedTasks}
        onRunPlans={(ids, date) => void runPlans(ids, date)}
        onOpenSettings={() => setSettingsOpen(true)}
        onNewProject={() => setProjectDialog({ open: true, editing: null })}
        onJumpToTask={jumpToTask}
        onPreviewImage={previewImage}
        onWarning={warn}
        materialHandlers={materialHandlers}
      />

      <ProjectModal
        open={projectDialog.open}
        editing={projectDialog.editing}
        onClose={() => setProjectDialog((d) => ({ ...d, open: false }))}
        onSaved={(saved) => {
          const isEdit = projectsRef.current.some((p) => p.id === saved.id);
          setProjects((prev) =>
            prev.some((p) => p.id === saved.id) ? prev.map((p) => (p.id === saved.id ? saved : p)) : [...prev, saved],
          );
          void api
            .getProjectProfile(saved.id)
            .then((prof) => setProfiles((prev) => ({ ...prev, [saved.id]: prof })))
            .catch(() => {});
          showToast(isEdit ? '已保存' : `已添加 ${saved.name}`, 'success');
        }}
      />

      <ProjectProfileModal
        open={profileDialog.open}
        project={profileDialog.project}
        profile={profileDialog.project ? profiles[profileDialog.project.id] ?? null : null}
        today={dates.today}
        settings={settings}
        queue={queue}
        onClose={() => setProfileDialog((d) => ({ ...d, open: false }))}
        onUpdated={(projectId, profile) => setProfiles((prev) => ({ ...prev, [projectId]: profile }))}
        onProjectUpdated={(updated) => {
          setProjects((prev) => prev.map((p) => (p.id === updated.id ? updated : p)));
          setProfileDialog((prev) => (prev.project?.id === updated.id ? { ...prev, project: updated } : prev));
        }}
        onRequestConsentAndRefresh={requestConsentAndRefreshProfile}
        onRunQueueItemNow={runQueueItemNow}
        onCancelQueueItem={cancelQueueItem}
        onToast={(msg) => showToast(msg)}
      />

      <SettingsModal
        open={settingsOpen}
        settings={settings}
        loginStatus={loginStatus}
        onClose={() => setSettingsOpen(false)}
        onSaved={setSettings}
        onHistoryCleaned={() => void refreshAll()}
        onToast={(msg) => showToast(msg)}
      />

      <ConsentQuickModal
        open={consent.open}
        settings={settings}
        actionLabel={
          consent.target?.kind === 'compose'
            ? (consent.target.action === 'ask' ? '同意并提问' : '同意并重新生成')
            : consent.target?.kind === 'profile'
            ? '同意并分析'
            : consent.target?.kind === 'queueItem'
              ? '同意并执行'
              : consent.target?.kind === 'retryRoute'
                ? '同意并识别'
                : '同意并规划'
        }
        onClose={closeConsent}
        onConfirm={confirmConsentAndRun}
      />

      <ImageLightbox
        open={lightbox.open}
        src={lightbox.src}
        caption={lightbox.caption}
        onClose={() => setLightbox((l) => ({ ...l, open: false }))}
      />

      <AlertDialog open={deleteDialog.open} onOpenChange={(open) => !open && setDeleteDialog((d) => ({ ...d, open: false }))}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>移除「{deleteDialog.project?.name}」？</AlertDialogTitle>
            <AlertDialogDescription>该项目的素材与计划会一并清除，本地代码不受影响。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction destructive onClick={() => void confirmDeleteProject()}>
              移除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Toast toast={toast} visible={toastVisible} />
    </div>
  );
}

import { useMemo, useState } from 'react';
import {
  Brain,
  Check,
  ChevronDown,
  FileCode2,
  FolderSearch,
  Search,
  Sparkles,
  X,
} from 'lucide-react';
import { formatElapsed } from '../lib/dates';
import { formatErrorFriendly, formatStageLabel, type ErrorAction } from '../lib/errors';
import { useNow } from '../lib/hooks';
import { PLAN_PHASES, stagePhase } from '../lib/plan';
import { cn } from '../lib/utils';
import type { BackendError, PlanRun, ProgressEvent, ProgressStep } from '../types';
import { Button } from './ui/button';
import { Spinner } from './ui/spinner';

interface RunStatusProps {
  run: PlanRun;
  progress: ProgressEvent | null;
  onCancel: (runId: string) => void;
  className?: string;
}

function StepIcon({ kind, done }: { kind: string; done: boolean }) {
  if (done) {
    return <Check className="size-3 shrink-0 text-emerald-600" strokeWidth={2.2} />;
  }
  const cls = 'size-3 shrink-0 text-ink';
  switch (kind) {
    case 'search':
      return <Search className={cls} strokeWidth={2} />;
    case 'read':
      return <FileCode2 className={cls} strokeWidth={2} />;
    case 'list':
      return <FolderSearch className={cls} strokeWidth={2} />;
    case 'think':
      return <Brain className={cls} strokeWidth={2} />;
    case 'generate':
      return <Sparkles className={cls} strokeWidth={2} />;
    default:
      return <Spinner className="size-3 shrink-0 text-zinc-500" />;
  }
}

function defaultStageDetail(stage: string): string {
  switch (stage) {
    case 'queued':
      return '排队等待当前后台任务完成…';
    case 'checkingRuntime':
      return '正在检查 Codex 运行环境与连接状态…';
    case 'starting':
      return '正在扫描项目索引并启动只读分析沙箱…';
    case 'planning':
      return '正在理解需求、截图与项目上下文…';
    case 'readingProject':
      return '正在检索并核对项目前后端代码…';
    case 'thinking':
      return '正在综合代码上下文与依赖关系…';
    case 'generating':
      return '正在输出结构化任务与执行 Prompt…';
    case 'validating':
      return '正在校验计划结构、依赖关系与引用路径…';
    default:
      return '正在分析需求与代码…';
  }
}

function computeActivePhasePercent(
  phase: number,
  stage: string,
  stepCount: number,
  filesRead: number,
  elapsedMs: number,
): number {
  if (phase === 0) {
    if (stage === 'queued') return 18;
    if (stage === 'checkingRuntime') return 48;
    return 78;
  }
  if (phase === 1) {
    const stepSignal = 1 - Math.exp(-(stepCount + filesRead * 0.45) / 5.5);
    const timeSignal = 1 - Math.exp(-Math.max(0, elapsedMs - 3000) / 140000);
    return Math.round(14 + 74 * Math.min(0.96, Math.max(stepSignal, timeSignal * 0.65)));
  }
  if (phase === 2) {
    const genSignal = 1 - Math.exp(-Math.max(0, elapsedMs) / 45000);
    return Math.round(36 + 50 * genSignal);
  }
  return 76;
}

/** Live planning status: stage, timer, four-phase progress bar, and real-time step trace. */
export function RunStatus({ run, progress, onCancel, className }: RunStatusProps) {
  const [expanded, setExpanded] = useState(false);

  const stage = progress?.stage ?? (run.state === 'queued' ? 'queued' : 'starting');
  const phase = stagePhase(stage);
  const baseMs = progress?.elapsedMs ?? run.elapsedMs ?? 0;
  const stepCount = progress?.stepCount ?? 0;
  const filesRead = progress?.filesRead ?? 0;
  const steps = progress?.steps ?? [];
  const latestStep: ProgressStep | null = steps.length > 0 ? steps[steps.length - 1] : null;

  // Anchor the server-reported elapsed time to local time, then tick locally.
  const anchor = useMemo(() => ({ ms: baseMs, at: Date.now() }), [baseMs]);
  // Anchor the latest activity update to detect multi-second silent reasoning pauses.
  const activityKey = `${stage}|${progress?.detail ?? ''}|${steps.length}|${latestStep?.id ?? ''}|${latestStep?.done ? '1' : '0'}`;
  const lastActivityAt = useMemo(() => Date.now(), [activityKey]);

  const now = useNow(run.state !== 'queued');
  const elapsed = run.state === 'queued' ? 0 : anchor.ms + Math.max(0, now - anchor.at);
  const silentSec = run.state === 'queued' ? 0 : Math.floor(Math.max(0, now - lastActivityAt) / 1000);

  const activePct = computeActivePhasePercent(phase, stage, stepCount, filesRead, elapsed);

  // Build newest-first trace. If the latest step already completed and Codex is
  // silently reasoning for >= 6s before its next tool call or final JSON output,
  // synthesize a calm live heartbeat line so the UI never looks frozen.
  const showSilentThinking =
    run.state !== 'queued' &&
    phase >= 1 &&
    phase <= 2 &&
    silentSec >= 6 &&
    (!latestStep || latestStep.done);

  const currentLabel = showSilentThinking
    ? phase === 2
      ? `正在生成结构化任务与执行 Prompt（已等待 ${silentSec}s）`
      : filesRead > 0
        ? `深度推理中（已思考 ${silentSec}s，正在整合刚读取的 ${filesRead} 个文件…）`
        : `深度推理中（已思考 ${silentSec}s，正在综合需求与代码上下文…）`
    : (latestStep && !latestStep.done ? latestStep.label : progress?.detail) || defaultStageDetail(stage);

  const currentKind = showSilentThinking
    ? phase === 2
      ? 'generate'
      : 'think'
    : (latestStep && !latestStep.done ? latestStep.kind : progress?.stepKind) || 'stage';

  // Completed history steps (newest first), excluding whichever step is already displayed as the active row.
  const historySteps = useMemo(() => {
    const list: ProgressStep[] = [];
    for (let i = steps.length - 1; i >= 0; i--) {
      const s = steps[i];
      if (!showSilentThinking && i === steps.length - 1 && !s.done) continue;
      list.push(s);
    }
    return list;
  }, [steps, showSilentThinking]);

  const visibleHistory = expanded ? historySteps : historySteps.slice(0, 2);
  const hiddenCount = Math.max(0, historySteps.length - 2);

  return (
    <div
      className={cn(
        'rounded-xl border border-hairline bg-white px-4 pb-3.5 pt-3 shadow-card animate-blur-in',
        className,
      )}
    >
      <div className="flex items-center gap-2">
        <Spinner className="size-4 shrink-0 text-zinc-600" />
        <span key={stage} className="inline-block animate-text-blur text-body font-medium text-ink">
          {formatStageLabel(stage)}
        </span>
        {run.state !== 'queued' && (
          <span className="text-meta tabular-nums text-zinc-400">{formatElapsed(elapsed)}</span>
        )}
        {(stepCount > 0 || filesRead > 0) && (
          <span className="hidden items-center gap-1.5 text-meta tabular-nums text-zinc-500 sm:inline-flex">
            <span className="text-zinc-300">·</span>
            {stepCount > 0 && <span>已执行 {stepCount} 步</span>}
            {filesRead > 0 && <span>· 读取 {filesRead} 个文件</span>}
          </span>
        )}
        <div className="-mr-1.5 ml-auto flex items-center gap-1">
          {hiddenCount > 0 && (
            <Button
              variant="ghost"
              size="sm"
              className="gap-1 px-2 text-meta text-zinc-500 hover:text-ink"
              onClick={() => setExpanded((v) => !v)}
            >
              <span>{expanded ? '收起轨迹' : `轨迹 (${historySteps.length})`}</span>
              <ChevronDown
                className={cn('size-3.5 transition-transform duration-200', expanded && 'rotate-180')}
              />
            </Button>
          )}
          <Button variant="ghost" size="sm" onClick={() => onCancel(run.id)}>
            取消
          </Button>
        </div>
      </div>

      <div className="mt-2.5 grid grid-cols-4 gap-1.5">
        {PLAN_PHASES.map((label, i) => (
          <div key={label}>
            <div className="relative h-[3.5px] overflow-hidden rounded-full bg-zinc-100">
              <span
                className={cn(
                  'absolute inset-y-0 left-0 rounded-full bg-ink transition-[width] duration-700 ease-out',
                  i > phase && 'opacity-0',
                )}
                style={{ width: i < phase ? '100%' : i === phase ? `${activePct}%` : '0%' }}
              />
              {i === phase && (
                <span className="absolute inset-y-0 left-0 w-1/2 animate-shimmer rounded-full bg-linear-to-r from-ink/0 via-ink/55 to-ink/0" />
              )}
            </div>
            <div
              className={cn(
                'mt-1.5 text-meta transition-colors duration-300',
                i === phase ? 'font-medium text-ink' : i < phase ? 'text-zinc-500' : 'text-zinc-400',
              )}
            >
              {label}
            </div>
          </div>
        ))}
      </div>

      <div className="mt-2.5 rounded-lg border border-zinc-200/75 bg-zinc-50/80 px-3 py-2">
        <div className="flex items-center gap-2 text-[12.5px] leading-snug text-ink">
          <StepIcon kind={currentKind} done={false} />
          <span
            key={currentLabel}
            title={currentLabel}
            className="min-w-0 flex-1 truncate font-medium text-zinc-800"
          >
            {currentLabel}
          </span>
          {run.state !== 'queued' && (
            <span className="shrink-0 text-[11px] font-medium text-zinc-400">进行中</span>
          )}
        </div>

        {visibleHistory.length > 0 && (
          <ul
            className={cn(
              'mt-1.5 space-y-1 border-t border-zinc-200/60 pt-1.5',
              expanded && 'max-h-40 overflow-y-auto pr-1',
            )}
          >
            {visibleHistory.map((step) => (
              <li
                key={step.id}
                className="flex items-center gap-2 text-[12px] leading-snug text-zinc-500"
              >
                <StepIcon kind={step.kind} done={step.done} />
                <span title={step.label} className="min-w-0 flex-1 truncate">
                  {step.label}
                </span>
                {step.elapsedMs > 0 && (
                  <span className="shrink-0 text-[11px] tabular-nums text-zinc-400">
                    {formatElapsed(step.elapsedMs)}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

interface ErrorCardProps {
  error: BackendError;
  onAction?: (action: ErrorAction) => void;
  onRetry?: () => void;
  onDismiss: () => void;
  className?: string;
}

const ACTION_LABEL: Record<ErrorAction, string> = { consent: '授权', login: '登录', settings: '设置' };

/** Failure card with a 2px signal line on the left edge. */
export function ErrorCard({ error, onAction, onRetry, onDismiss, className }: ErrorCardProps) {
  const friendly = formatErrorFriendly(error);
  return (
    <div
      role="alert"
      className={cn(
        'rounded-xl border border-hairline bg-white px-4 py-3 shadow-card',
        'animate-blur-in',
        className,
      )}
    >
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1 pt-px">
          <p className="text-body font-medium text-ink">{friendly.title}</p>
          {friendly.detail && <p className="mt-0.5 text-ui text-zinc-500">{friendly.detail}</p>}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {friendly.action && onAction && (
            <Button size="sm" variant="secondary" onClick={() => onAction(friendly.action!)}>
              {ACTION_LABEL[friendly.action]}
            </Button>
          )}
          {onRetry && !friendly.action && (
            <Button size="sm" variant="secondary" onClick={onRetry}>
              重试
            </Button>
          )}
          <Button size="icon-sm" variant="ghost" onClick={onDismiss} aria-label="忽略">
            <X />
          </Button>
        </div>
      </div>
    </div>
  );
}

import { memo, useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CircleHelp,
  CornerDownRight,
  FileCode2,
  FileText,
  GitPullRequest,
  History,
  Image as ImageIcon,
  Link2,
  Merge,
  MessageSquareText,
  RotateCw,
  Shuffle,
  Split,
  Trash2,
} from 'lucide-react';
import { api } from '../lib/api';
import { dayTitle, formatClock } from '../lib/dates';
import { downstreamDependentIds, taskGroup, type BatchView } from '../lib/plan';
import { cn } from '../lib/utils';
import type { DateContext, Evidence, ImageMeta, PlanQuestion, PlanTask, RelatedTaskRef, TaskQA, TodoItem } from '../types';
import { CopyButton } from './CopyButton';
import { QuestionCard, type ClarifyPayload } from './QuestionCard';
import { ScreenshotThumb } from './ScreenshotThumb';
import { StepCheck } from './StepCheck';
import { Button } from './ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from './ui/collapsible';

export interface TaskHandlers {
  onToggleDone: (taskId: string, done: boolean) => void;
  onDefer: (taskId: string, target: 'today' | 'tomorrow') => void;
  onDelete: (taskId: string) => Promise<boolean>;
  onTargetTask: (taskId: string, prefill?: string) => void;
  onJumpToTask: (taskId: string) => void;
  onJumpToRelatedTask?: (ref: RelatedTaskRef) => void;
  onJumpToTodo: (todoId: string) => void;
  onPreviewImage: (src: string, caption?: string) => void;
  onWarning: (message: string) => void;
}

export type TaskCompletionPhase = 'idle' | 'striking' | 'moving';

interface Props extends TaskHandlers {
  projectId: string;
  dates: DateContext;
  date: string;
  task: PlanTask;
  number: number;
  isNext: boolean;
  isLast: boolean;
  view: BatchView;
  questions: PlanQuestion[];
  running: boolean;
  todoById: ReadonlyMap<string, TodoItem>;
  imageById: ReadonlyMap<string, ImageMeta>;
  moveTarget: 'today' | 'tomorrow';
  fresh: boolean;
  index: number;
  completionPhase?: TaskCompletionPhase;
  savingDone?: boolean;
  suppressEnterAnim?: boolean;
  onClarifyQuestion: (payload: ClarifyPayload) => Promise<boolean>;
  onRunPlan: () => void;
}

const GROUP_ICON = { merge: Merge, split: Split, regroup: Shuffle } as const;

function groupText(kind: 'merge' | 'split' | 'regroup', count: number) {
  if (kind === 'merge') return `合并 ${count} 条`;
  if (kind === 'regroup') return `重组 ${count} 条`;
  return '拆分';
}

function shortPath(path: string): string {
  if (path.length <= 40) return path;
  const parts = path.split('/');
  return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : path;
}

function formatCrossDayPrefix(targetDate: string | undefined, dates: DateContext): string {
  if (!targetDate) return '其他日期';
  if (targetDate === dates.today) return '今日';
  if (targetDate === dates.tomorrow) return '明日';
  const [y, m, d] = dates.today.split('-').map(Number);
  if (y && m && d) {
    const prev = new Date(y, m - 1, d - 1);
    const yesterday = `${prev.getFullYear()}-${String(prev.getMonth() + 1).padStart(2, '0')}-${String(prev.getDate()).padStart(2, '0')}`;
    if (targetDate === yesterday) return '昨日';
  }
  return dayTitle(targetDate, dates);
}

export const TaskItem = memo(function TaskItem({
  projectId,
  dates,
  date,
  task,
  number,
  isNext,
  isLast,
  view,
  questions,
  running,
  todoById,
  imageById,
  moveTarget,
  fresh,
  index,
  completionPhase = 'idle',
  savingDone = false,
  suppressEnterAnim = false,
  onToggleDone,
  onDefer,
  onDelete,
  onTargetTask,
  onClarifyQuestion,
  onRunPlan,
  onJumpToTask,
  onJumpToRelatedTask,
  onJumpToTodo,
  onPreviewImage,
  onWarning,
}: Props) {
  // Only the next ready step (or a blocked step waiting on clarification) is open by default.
  const [override, setOverride] = useState<boolean | null>(null);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const [qaOpen, setQaOpen] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const discussions = (task.discussions ?? []).filter((entry) => !entry.archived);
  const history = (task.discussions ?? []).filter((entry) => entry.archived);
  const prevQACount = useRef(discussions.length);
  useEffect(() => {
    if (discussions.length > prevQACount.current) {
      setOverride(true);
      setQaOpen(true);
    }
    prevQACount.current = discussions.length;
  }, [discussions.length]);

  useEffect(() => {
    setOverride(null);
  }, [task.done, isNext]);

  const hasQuestions = questions.length > 0;
  const open = override ?? ((isNext && !task.done) || (task.blocked && hasQuestions));
  const group = taskGroup(task, view.splitSourceIds);
  const GroupIcon = group ? GROUP_ICON[group.kind] : null;
  const deps = (task.dependencyIds ?? [])
    .map((id) => ({ id, n: view.numberById.get(id) }))
    .filter((d): d is { id: string; n: number } => typeof d.n === 'number');
  const sources = task.sourceIds ?? [];
  const images = (task.imageIds ?? [])
    .map((id) => imageById.get(id))
    .filter((im): im is ImageMeta => Boolean(im));
  const evidence = task.evidence ?? [];
  const relatedRefs = (task.relatedTasks ?? []).filter((r) => Boolean(r.taskId) && Boolean(r.reason));
  const showCarried = Boolean(task.carriedFrom && task.carriedFrom !== date);
  const hasPR = Boolean(task.prNumber?.trim());
  const hasCompletionNote = Boolean(task.completionNote?.trim());
  const hasMeta =
    Boolean(group) ||
    deps.length > 0 ||
    relatedRefs.length > 0 ||
    hasPR ||
    task.blocked ||
    hasQuestions ||
    showCarried ||
    discussions.length > 0 ||
    history.length > 0;
  const delay = index * 70;

  const unansweredCount = questions.filter((q) => !q.answer?.trim()).length;
  const downstreamNumbers = !task.done
    ? downstreamDependentIds(task.id, view.tasks)
        .map((id) => view.numberById.get(id))
        .filter((n): n is number => typeof n === 'number')
        .sort((a, b) => a - b)
    : [];
  const moveLabel =
    moveTarget === 'tomorrow'
      ? '顺延明日'
      : task.carriedFrom === dates.today
        ? '移回今日'
        : '移至今日';
  const moveVerb = moveTarget === 'tomorrow' ? '顺延至明日计划' : moveLabel + '计划';
  const deferTitle =
    downstreamNumbers.length > 0
      ? `${moveVerb}（将连同后置任务 ${downstreamNumbers.map((n) => `#${n}`).join('、')} 一起移动）`
      : `直接${moveVerb}（保留 Prompt 与截图）`;

  const handleDelete = async () => {
    if (deleting) return;
    setDeleting(true);
    await new Promise((r) => window.setTimeout(r, 180));
    const ok = await onDelete(task.id);
    if (!ok) setDeleting(false);
  };

  const metaRow = (
    <div className="mt-2 flex flex-wrap items-center gap-1.5 text-meta">
      {(task.blocked || hasQuestions) && (
        <span
          className={cn(
            'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-medium transition-colors duration-200',
            hasQuestions
              ? unansweredCount > 0
                ? 'border-amber-200/80 bg-amber-50 text-amber-800'
                : 'border-emerald-200/80 bg-emerald-50 text-emerald-700'
              : 'border-rose-200/80 bg-rose-50 text-rose-700',
          )}
        >
          <span
            className={cn(
              'size-1.5 rounded-full transition-colors duration-200',
              hasQuestions
                ? unansweredCount > 0
                  ? 'bg-amber-500'
                  : 'bg-emerald-500'
                : 'bg-rose-500',
            )}
          />
          <span
            key={hasQuestions ? (unansweredCount > 0 ? `pending:${unansweredCount}` : 'answered') : 'blocked'}
            className="inline-block animate-text-blur"
          >
            {hasQuestions
              ? unansweredCount > 0
                ? unansweredCount > 1
                  ? `待澄清 · ${unansweredCount}`
                  : '待澄清'
                : '已澄清'
              : '等待前置'}
          </span>
        </span>
      )}
      {showCarried && task.carriedFrom && (
        <span className="inline-flex items-center gap-1 rounded-full border border-sky-200/80 bg-sky-50 px-2.5 py-0.5 font-medium text-sky-700">
          <ArrowRight className="size-3 text-sky-500" />
          {task.carriedFrom > date ? '移自' : '顺延自'} {dayTitle(task.carriedFrom, dates)}
        </span>
      )}
      {group && GroupIcon && (
        <span className="inline-flex items-center gap-1 rounded-full border border-zinc-200/80 bg-zinc-100/80 px-2.5 py-0.5 font-medium text-zinc-600">
          <GroupIcon className="size-3 text-zinc-500" />
          {groupText(group.kind, group.count)}
        </span>
      )}
      {deps.length > 0 && (
        <span className="inline-flex items-center gap-1 rounded-full border border-zinc-200/80 bg-zinc-100/80 px-2.5 py-0.5 text-zinc-600">
          <CornerDownRight className="size-3 text-zinc-400" />
          <span>依赖</span>
          {deps.map((d) => (
            <button
              key={d.id}
              type="button"
              onClick={() => onJumpToTask(d.id)}
              className="font-semibold tabular-nums text-zinc-800 underline-offset-2 transition-colors hover:text-ink hover:underline"
            >
              #{d.n}
            </button>
          ))}
        </span>
      )}
      {relatedRefs.map((rel) => {
        const prefix = formatCrossDayPrefix(rel.targetDate, dates);
        const numLabel = rel.number ? `#${rel.number}` : '';
        const text = numLabel ? `与${prefix} ${numLabel} 相关` : `与${prefix}任务相关`;
        const tip = [rel.title, rel.reason].filter(Boolean).join(' · ');
        return (
          <button
            key={`${rel.targetDate ?? ''}:${rel.taskId}`}
            type="button"
            title={tip}
            onClick={() => onJumpToRelatedTask?.(rel)}
            className="inline-flex items-center gap-1 rounded-full border border-zinc-200/80 bg-subtle px-2.5 py-0.5 font-medium text-zinc-600 transition-colors hover:border-zinc-300 hover:bg-zinc-100 hover:text-ink"
          >
            <Link2 className="size-3 text-zinc-400" />
            <span className="tabular-nums">{text}</span>
          </button>
        );
      })}
      {hasPR && (
        task.prUrl ? (
          <button
            type="button"
            onClick={() => void api.openExternalURL(task.prUrl!)}
            title={`打开 ${task.prUrl}`}
            className="inline-flex items-center gap-1 rounded-full border border-emerald-200/80 bg-emerald-50 px-2.5 py-0.5 font-medium tabular-nums text-emerald-700 transition-colors hover:border-emerald-300 hover:bg-emerald-100/70"
          >
            <GitPullRequest className="size-3 text-emerald-600" />
            PR {task.prNumber}
          </button>
        ) : (
          <span className="inline-flex items-center gap-1 rounded-full border border-emerald-200/80 bg-emerald-50 px-2.5 py-0.5 font-medium tabular-nums text-emerald-700">
            <GitPullRequest className="size-3 text-emerald-600" />
            PR {task.prNumber}
          </span>
        )
      )}
      {(discussions.length > 0 || history.length > 0) && (
        <span className="inline-flex items-center gap-1 rounded-full border border-hairline bg-subtle px-2.5 py-0.5 font-medium text-zinc-600">
          {discussions.length > 0 ? (
            <MessageSquareText className="size-3" />
          ) : (
            <History className="size-3 text-zinc-400" />
          )}
          {discussions.length > 0 && history.length > 0
            ? `问答 ${discussions.length} · 历史 ${history.length}`
            : discussions.length > 0
              ? `问答 ${discussions.length}`
              : `历史问答 ${history.length}`}
        </span>
      )}
    </div>
  );

  // Kept in signature for compatibility with callers; card layout separates tasks cleanly without a vertical rail.
  void isLast;

  return (
    <li
      id={`task-${task.id}`}
      data-task-id={task.id}
      data-completion-phase={completionPhase}
      className={cn(
        'group/task relative rounded-2xl border px-5 py-4 [--flash-inset:0px]',
        'transition-[border-color,box-shadow,background-color,opacity] duration-200 ease-out-quint',
        completionPhase === 'moving'
          ? 'z-10 border-zinc-200/90 bg-white shadow-card-active'
          : task.done
            ? 'border-hairline bg-white/75'
            : isNext
              ? 'border-zinc-300 bg-white shadow-card-active'
              : task.blocked
                ? 'border-amber-200/75 bg-white shadow-card hover:border-amber-300/80'
                : 'border-hairline bg-white shadow-card hover:border-zinc-300/80',
        deleting && 'pointer-events-none scale-[0.985] opacity-0 transition-[opacity,transform]',
        fresh && !suppressEnterAnim && 'animate-rise',
      )}
      style={fresh && !suppressEnterAnim ? { animationDelay: `${delay}ms` } : undefined}
    >
      <div className="grid grid-cols-[28px_minmax(0,1fr)] gap-x-3.5">
        <div className="pt-0.5">
          <StepCheck
            number={number}
            done={task.done}
            isNext={isNext}
            blocked={task.blocked}
            saving={savingDone}
            onCheckedChange={(done) => onToggleDone(task.id, done)}
          />
        </div>

        <div className="min-w-0">
          <div className="flex items-start gap-3">
            <h3 className="min-w-0 flex-1">
              <button
                type="button"
                onClick={() => setOverride(!open)}
                aria-expanded={open}
                className={cn(
                  'w-full rounded-sm pt-[2px] text-left text-task outline-none transition-colors duration-300 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-950/20',
                  task.done
                    ? 'font-medium text-zinc-400 hover:text-zinc-600'
                    : 'font-semibold text-ink',
                )}
              >
                <span
                  data-task-title=""
                  className={cn(
                    completionPhase === 'striking'
                      ? 'ms-strike-sweep'
                      : completionPhase === 'moving'
                        ? 'ms-strike-held'
                        : task.done && 'line-through decoration-zinc-300',
                  )}
                >
                  {task.title}
                </span>
              </button>
            </h3>
            <div className="flex shrink-0 items-center gap-1">
              {!task.done && (
                <>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => onTargetTask(task.id)}
                    className="opacity-0 transition-opacity group-hover/task:opacity-100 focus-visible:opacity-100"
                    title={`@#${number} 对该任务提问或调整并重新生成`}
                  >
                    <MessageSquareText />
                    讨论任务
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => onDefer(task.id, moveTarget)}
                    className="opacity-0 transition-opacity group-hover/task:opacity-100 focus-visible:opacity-100"
                    title={deferTitle}
                  >
                    {moveLabel}
                    {downstreamNumbers.length > 0 && (
                      <span className="tabular-nums text-zinc-400">+{downstreamNumbers.length}</span>
                    )}
                  </Button>
                </>
              )}
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={deleting}
                onClick={() => void handleDelete()}
                className="text-zinc-400 opacity-0 transition-opacity hover:text-signal group-hover/task:opacity-100 focus-visible:opacity-100"
                title="删除任务"
                aria-label="删除任务"
              >
                <Trash2 />
              </Button>
              {!task.blocked && (
                <CopyButton
                  text={task.prompt}
                  variant={isNext ? 'primary' : task.done ? 'ghost' : 'secondary'}
                  className={cn(!isNext && !open && 'opacity-0 group-hover/task:opacity-100 focus-visible:opacity-100')}
                  onError={onWarning}
                />
              )}
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={() => setOverride(!open)}
                title={open ? '收起详情' : '展开详情'}
                aria-label={open ? '收起详情' : '展开详情'}
                className="text-zinc-400 hover:text-ink"
              >
                <ChevronDown
                  className={cn('size-4 transition-transform duration-300 ease-out-quint', open && 'rotate-180')}
                />
              </Button>
            </div>
          </div>

          {hasMeta && !task.done && metaRow}

          {task.done && !open && (hasPR || hasCompletionNote) && (
            <div className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-meta text-zinc-500">
              {hasPR && (
                task.prUrl ? (
                  <button
                    type="button"
                    onClick={() => void api.openExternalURL(task.prUrl!)}
                    className="inline-flex items-center gap-1 rounded-full border border-emerald-200/80 bg-emerald-50 px-2 py-0.5 font-medium tabular-nums text-emerald-700 transition-colors hover:border-emerald-300"
                  >
                    <GitPullRequest className="size-3 text-emerald-600" />
                    PR {task.prNumber}
                  </button>
                ) : (
                  <span className="inline-flex items-center gap-1 rounded-full border border-emerald-200/80 bg-emerald-50 px-2 py-0.5 font-medium tabular-nums text-emerald-700">
                    <GitPullRequest className="size-3 text-emerald-600" />
                    PR {task.prNumber}
                  </span>
                )
              )}
              {hasCompletionNote && (
                <span className="min-w-0 flex-1 truncate text-zinc-500" title={task.completionNote}>
                  {task.completionNote}
                </span>
              )}
            </div>
          )}

          <Collapsible open={open}>
            <CollapsibleContent>
              {hasMeta && task.done && metaRow}

              {hasCompletionNote && (
                <div className="mt-3 rounded-xl border border-hairline bg-subtle px-3.5 py-2.5 text-ui text-zinc-700">
                  <div className="mb-1 flex items-center gap-1.5 text-meta font-medium text-zinc-500">
                    <CheckCircle2 className="size-3.5 text-emerald-600" />
                    <span>完成说明</span>
                    {task.completedBy === 'ai' && (
                      <span className="rounded-full border border-hairline bg-white px-1.5 py-px text-[11px] text-zinc-500">
                        AI 登记
                      </span>
                    )}
                  </div>
                  <p className="whitespace-pre-wrap text-ui text-zinc-700">{task.completionNote}</p>
                </div>
              )}

              {hasQuestions && (
                <div
                  className={cn(
                    'mt-4 rounded-xl border p-3.5 transition-colors duration-200',
                    unansweredCount > 0
                      ? 'border-amber-200/80 bg-amber-50/45'
                      : 'border-emerald-200/75 bg-emerald-50/35',
                  )}
                >
                  <div className="flex flex-wrap items-center gap-2 text-meta">
                    {unansweredCount > 0 ? (
                      <CircleHelp className="size-3.5 shrink-0 text-amber-600" />
                    ) : (
                      <CheckCircle2 className="size-3.5 shrink-0 text-emerald-600" />
                    )}
                    <span
                      key={unansweredCount > 0 ? `q-open:${unansweredCount}` : 'q-done'}
                      className={cn(
                        'inline-block font-semibold animate-text-blur',
                        unansweredCount > 0 ? 'text-amber-900' : 'text-emerald-800',
                      )}
                    >
                      {unansweredCount > 0
                        ? `待你确认 · ${unansweredCount}/${questions.length}`
                        : `已完成澄清 · ${questions.length} 项`}
                    </span>
                    <span
                      className={cn(
                        'ml-auto text-meta',
                        unansweredCount > 0 ? 'text-amber-700/75' : 'text-emerald-700/75',
                      )}
                    >
                      {unansweredCount > 0 ? '回答后自动写入下方 Prompt' : '已同步至下方 Prompt'}
                    </span>
                  </div>
                  <div className="mt-2.5 space-y-2.5">
                    {questions.map((q) => (
                      <QuestionCard
                        key={q.id}
                        projectId={projectId}
                        date={date}
                        question={q}
                        carriedTask={task.carriedFrom ? task : undefined}
                        running={running}
                        embedded
                        onClarifyQuestion={onClarifyQuestion}
                        onRunPlan={onRunPlan}
                        onWarning={onWarning}
                      />
                    ))}
                  </div>
                </div>
              )}

              <PromptSlip prompt={task.prompt} blocked={task.blocked} />

              {discussions.length > 0 && (
                <TaskDiscussionPanel
                  label="本版问答"
                  discussions={discussions}
                  open={qaOpen}
                  onOpenChange={setQaOpen}
                  onFollowUp={task.done ? undefined : () => onTargetTask(task.id)}
                  onApplySuggestion={task.done ? undefined : (suggestion) => onTargetTask(task.id, suggestion)}
                />
              )}

              {history.length > 0 && (
                <TaskDiscussionPanel
                  label="历史问答"
                  archived
                  discussions={history}
                  open={historyOpen}
                  onOpenChange={setHistoryOpen}
                />
              )}

              {sources.length === 0 && images.length > 0 && (
                <div className="mt-3 flex flex-wrap gap-1.5">
                  {images.map((im, i) => (
                    <ScreenshotThumb
                      key={im.id}
                      image={im}
                      size="sm"
                      onClick={(src) => onPreviewImage(src, `#${number} 截图 ${i + 1}`)}
                    />
                  ))}
                </div>
              )}

              {(sources.length > 0 || evidence.length > 0) && (
                <Collapsible open={sourcesOpen} onOpenChange={setSourcesOpen}>
                  <div className="mt-3.5 flex flex-wrap items-center gap-x-2.5 gap-y-1.5 border-t border-zinc-100 pt-2.5">
                    {sources.length > 0 && (
                      <CollapsibleTrigger className="group/src -ml-1.5 inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-meta font-medium text-zinc-600 outline-none transition-colors hover:bg-zinc-950/[0.04] hover:text-ink focus-visible:outline-2 focus-visible:outline-zinc-950/20">
                        <ChevronRight className="size-3.5 text-zinc-400 transition-transform duration-200 ease-out-quint group-data-[state=open]/src:rotate-90" />
                        来源
                        <span className="tabular-nums text-zinc-400">{sources.length}</span>
                      </CollapsibleTrigger>
                    )}
                    <EvidenceList evidence={evidence} />
                  </div>
                  {sources.length > 0 && (
                    <CollapsibleContent>
                      <div className="space-y-2 pb-0.5 pt-2.5">
                        {sources.map((sid) => (
                          <SourceRow key={sid} todo={todoById.get(sid)} onJump={() => onJumpToTodo(sid)} />
                        ))}
                        {images.length > 0 && (
                          <div className="flex flex-wrap gap-1.5 pl-1">
                            {images.map((im, i) => (
                              <ScreenshotThumb
                                key={im.id}
                                image={im}
                                size="sm"
                                onClick={(src) => onPreviewImage(src, `#${number} 截图 ${i + 1}`)}
                              />
                            ))}
                          </div>
                        )}
                      </div>
                    </CollapsibleContent>
                  )}
                </Collapsible>
              )}
            </CollapsibleContent>
          </Collapsible>
        </div>
      </div>
    </li>
  );
});

function TaskDiscussionPanel({
  label,
  archived = false,
  discussions,
  open,
  onOpenChange,
  onFollowUp,
  onApplySuggestion,
}: {
  label: string;
  archived?: boolean;
  discussions: TaskQA[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onFollowUp?: () => void;
  onApplySuggestion?: (suggestion: string) => void;
}) {
  return (
    <div
      className={cn(
        'mt-3.5 rounded-xl border p-3.5',
        archived ? 'border-zinc-200/65 bg-zinc-50/45' : 'border-zinc-200/85 bg-zinc-50/75',
      )}
    >
      <Collapsible open={open} onOpenChange={onOpenChange}>
        <div className="flex items-center gap-2 text-meta">
          <CollapsibleTrigger
            className={cn(
              'group/qa inline-flex items-center gap-1.5 font-semibold outline-none',
              archived ? 'text-zinc-600' : 'text-zinc-900',
            )}
          >
            {archived ? (
              <History className="size-3.5 shrink-0 text-zinc-400" />
            ) : (
              <MessageSquareText className="size-3.5 shrink-0 text-zinc-600" />
            )}
            <span>{label} · {discussions.length} 条</span>
            <ChevronDown className="size-3.5 text-zinc-500 transition-transform duration-200 group-data-[state=open]/qa:rotate-180" />
          </CollapsibleTrigger>
          {archived && (
            <span className="ml-auto rounded-full border border-zinc-200/80 bg-white/80 px-2 py-0 text-[11px] font-normal text-zinc-400">
              旧版本 · 仅参考
            </span>
          )}
          {onFollowUp && (
            <button
              type="button"
              onClick={onFollowUp}
              className="ml-auto text-meta font-medium text-zinc-700 transition-colors hover:text-zinc-900"
            >
              继续追问
            </button>
          )}
        </div>
        <CollapsibleContent>
          <div className="mt-2.5 space-y-2.5">
            {discussions.map((qa) => (
              <div
                key={qa.id}
                className={cn(
                  'rounded-xl border px-3.5 py-3 shadow-[0_1px_2px_rgb(15_23_42/0.03)] animate-blur-in',
                  archived ? 'border-zinc-200/70 bg-white/80' : 'border-zinc-200/80 bg-white',
                )}
              >
                <div className="flex items-baseline justify-between gap-2">
                  <p
                    className={cn(
                      'min-w-0 flex-1 text-ui font-semibold leading-[1.55]',
                      archived ? 'text-zinc-700' : 'text-ink',
                    )}
                  >
                    问：{qa.question}
                  </p>
                  {qa.createdAt && (
                    <span className="shrink-0 text-meta tabular-nums text-zinc-400">
                      {formatClock(qa.createdAt)}
                    </span>
                  )}
                </div>
                <p
                  className={cn(
                    'mt-1.5 whitespace-pre-wrap break-words text-[13.5px] leading-[1.7] select-text',
                    archived ? 'text-zinc-600' : 'text-zinc-800',
                  )}
                >
                  {qa.answer}
                </p>
                {qa.evidence && qa.evidence.length > 0 && (
                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    <EvidenceList evidence={qa.evidence} />
                  </div>
                )}
                {onApplySuggestion && qa.suggestedAdjustment && (
                  <div className="mt-2.5 flex items-center gap-2 border-t border-zinc-100 pt-2">
                    <span className="min-w-0 flex-1 truncate text-meta text-zinc-500" title={qa.suggestedAdjustment}>
                      建议调整：{qa.suggestedAdjustment}
                    </span>
                    <Button
                      size="xs"
                      variant="secondary"
                      onClick={() => onApplySuggestion(qa.suggestedAdjustment!)}
                    >
                      <RotateCw />
                      填入调整
                    </Button>
                  </div>
                )}
              </div>
            ))}
          </div>
        </CollapsibleContent>
      </Collapsible>
    </div>
  );
}

function EvidenceList({ evidence }: { evidence: Evidence[] }) {
  if (evidence.length === 0) return null;
  const shown = evidence.slice(0, 3);
  return (
    <>
      {shown.map((ev, i) => (
        <span
          key={`${ev.path}:${ev.line}:${i}`}
          title={ev.note || ev.path}
          className="inline-flex min-w-0 max-w-[280px] items-center gap-1 rounded-md bg-zinc-100/85 px-2 py-0.5 font-mono text-meta text-zinc-600"
        >
          <FileCode2 className="size-3 shrink-0 text-zinc-400" />
          <span className="truncate">
            {shortPath(ev.path)}
            {ev.line > 0 ? `:${ev.line}` : ''}
          </span>
        </span>
      ))}
      {evidence.length > shown.length && (
        <span className="text-meta tabular-nums text-zinc-400">+{evidence.length - shown.length}</span>
      )}
    </>
  );
}

function SourceRow({ todo, onJump }: { todo: TodoItem | undefined; onJump: () => void }) {
  if (!todo) {
    return <p className="rounded-lg border border-hairline bg-subtle px-3 py-2 text-ui text-zinc-400">素材已移走</p>;
  }
  return (
    <button
      type="button"
      onClick={onJump}
      className="group/row block w-full rounded-lg border border-hairline bg-subtle px-3 py-2 text-left outline-none transition-colors duration-150 hover:border-zinc-300 hover:bg-zinc-100/60 focus-visible:border-ink"
    >
      <span className="flex items-center gap-2.5 text-meta text-zinc-400">
        <span className="tabular-nums">{formatClock(todo.createdAt)}</span>
        {todo.images.length > 0 && (
          <span className="inline-flex items-center gap-1">
            <ImageIcon className="size-3" />
            <span className="tabular-nums">{todo.images.length}</span>
          </span>
        )}
        <span className="text-zinc-600 opacity-0 transition-opacity group-hover/row:opacity-100">定位</span>
      </span>
      <span className="mt-0.5 line-clamp-3 whitespace-pre-wrap break-words text-ui text-zinc-700">
        {todo.text || '截图'}
      </span>
    </button>
  );
}

const COLLAPSED_PX = 196;

/** Execution prompt block: soft cool surface, clear label bar, readable native sans-serif typography, smooth height expand. */
function PromptSlip({ prompt, blocked }: { prompt: string; blocked: boolean }) {
  const preRef = useRef<HTMLPreElement | null>(null);
  const [fullHeight, setFullHeight] = useState(0);
  const [expanded, setExpanded] = useState(false);

  useLayoutEffect(() => {
    const el = preRef.current;
    if (!el) return;
    const measure = () => setFullHeight(el.scrollHeight);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [prompt]);

  const overflowing = fullHeight > COLLAPSED_PX + 40;
  const maxHeight = overflowing ? (expanded ? fullHeight : COLLAPSED_PX) : undefined;
  const hasClarified = prompt.includes('[已澄清]');

  return (
    <div className="mt-3.5 overflow-hidden rounded-xl border border-zinc-200/90 bg-subtle">
      <div className="flex flex-wrap items-center gap-2 border-b border-zinc-200/70 bg-zinc-100/65 px-3.5 py-2 text-meta">
        <FileText className="size-3.5 shrink-0 text-zinc-500" />
        <span className="font-semibold text-zinc-700">执行 Prompt</span>
        {hasClarified && (
          <span className="inline-flex items-center rounded-full border border-emerald-200/80 bg-emerald-50 px-2 py-0 text-meta font-medium text-emerald-700">
            已含澄清
          </span>
        )}
        {blocked && (
          <span className="ml-auto text-meta text-amber-700/85">解除阻塞后可复制</span>
        )}
      </div>
      <div className="relative">
        <div className="overflow-hidden transition-[max-height] duration-500 ease-out-quint" style={{ maxHeight }}>
          <pre
            ref={preRef}
            className={cn(
              'whitespace-pre-wrap break-words px-4 pt-3.5 font-sans text-[13.5px] leading-[1.75]',
              blocked ? 'text-zinc-700' : 'text-zinc-800',
              overflowing ? 'pb-12' : 'pb-3.5',
            )}
          >
            {prompt}
          </pre>
        </div>
        {overflowing && (
          <>
            <div
              aria-hidden
              className={cn(
                'pointer-events-none absolute inset-x-0 bottom-0 h-20 bg-linear-to-t from-subtle from-35% to-subtle/0 transition-opacity duration-300 ease-out-quint',
                expanded ? 'opacity-0' : 'opacity-100',
              )}
            />
            <div className="pointer-events-none absolute inset-x-0 bottom-0 flex h-11 items-end justify-center pb-2.5">
              <button
                type="button"
                onClick={() => setExpanded((v) => !v)}
                className="pointer-events-auto inline-flex h-6 items-center gap-1 rounded-full border border-zinc-200 bg-white pl-2.5 pr-2 text-meta font-medium text-zinc-600 shadow-card outline-none transition-colors hover:border-zinc-300 hover:text-ink focus-visible:outline-2 focus-visible:outline-zinc-950/20"
              >
                <span key={expanded ? 'less' : 'more'} className="inline-block animate-text-blur">
                  {expanded ? '收起' : '展开'}
                </span>
                <ChevronDown
                  className={cn('size-3.5 transition-transform duration-300 ease-out-quint', expanded && 'rotate-180')}
                />
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

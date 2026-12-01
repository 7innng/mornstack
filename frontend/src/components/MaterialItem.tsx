import { memo, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { ArrowRightLeft, Check, ChevronDown, Ellipsis, ImagePlus, Pencil, RefreshCw, Trash2, X } from 'lucide-react';
import { formatClock } from '../lib/dates';
import { formatRouteReason } from '../lib/errors';
import { useAutosize } from '../lib/hooks';
import { extractClipboardImageFiles, filesToPendingDrafts, revokeDraftUrl, revokeDraftUrls } from '../lib/images';
import type { TaskRef, TodoPlanInfo } from '../lib/plan';
import { cn } from '../lib/utils';
import type { DateContext, PendingImageDraft, Project, TodoItem } from '../types';
import { ScreenshotThumb } from './ScreenshotThumb';
import { Button, buttonVariants } from './ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './ui/dropdown-menu';
import { Input } from './ui/input';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Spinner } from './ui/spinner';

export interface MaterialHandlers {
  onPreviewImage: (src: string, caption?: string) => void;
  onUpdate: (todoId: string, text: string, retainedImageIds: string[], drafts: PendingImageDraft[]) => Promise<boolean>;
  onDelete: (todoId: string) => Promise<boolean>;
  onMove: (todoId: string, choice: 'today' | 'tomorrow') => Promise<boolean>;
  onAssign: (todoId: string, projectId: string, aliasHint?: string) => Promise<boolean>;
  onRetryRoute: (todoId: string) => Promise<void>;
  onJumpToTask: (ref: TaskRef) => void;
  onWarning: (message: string) => void;
}

interface Props extends MaterialHandlers {
  todo: TodoItem;
  domId: string;
  projects: Project[];
  dates: DateContext;
  plan?: TodoPlanInfo;
  taskRefById?: ReadonlyMap<string, TaskRef>;
  fresh?: boolean;
}

const MAX_IMAGES = 16;
const EXIT_MS = 240;

function needsConfirmation(todo: TodoItem, projects: Project[]) {
  return (
    todo.assignmentStatus === 'needs_confirmation' ||
    todo.assignmentStatus === 'unassigned' ||
    (todo.assignmentStatus !== 'routing' && !projects.some((p) => p.id === todo.projectId))
  );
}

/** One captured material: chat text and/or screenshots, routed to a project. */
export const MaterialItem = memo(function MaterialItem({
  todo,
  domId,
  projects,
  dates,
  plan,
  taskRefById,
  fresh,
  onPreviewImage,
  onUpdate,
  onDelete,
  onMove,
  onAssign,
  onRetryRoute,
  onJumpToTask,
  onWarning,
}: Props) {
  const [editing, setEditing] = useState(false);
  const [leaving, setLeaving] = useState(false);

  const needs = needsConfirmation(todo, projects);
  const candidates = needs ? (todo.routeCandidates ?? []).slice(0, 2) : [];
  const canRetryRoute =
    todo.assignmentStatus !== 'manual' && todo.assignmentStatus !== 'routing' && projects.length >= 2;

  const exitThen = async (action: () => Promise<boolean>) => {
    setLeaving(true);
    await new Promise((r) => window.setTimeout(r, EXIT_MS));
    const ok = await action();
    if (!ok) setLeaving(false);
  };

  const isToday = todo.targetDate === dates.today;
  const isTomorrow = todo.targetDate === dates.tomorrow;

  return (
    <li
      id={domId}
      className={cn(
        'grid transition-[grid-template-rows,opacity] duration-300 ease-out-quint [--flash-inset:0px]',
        leaving ? 'grid-rows-[0fr] opacity-0' : 'grid-rows-[1fr] opacity-100',
        fresh && 'animate-rise',
      )}
    >
      <div className="min-h-0 overflow-hidden">
        <div className="group/item relative px-5 py-4 transition-colors duration-150">
          {editing ? (
            <MaterialEditor
              todo={todo}
              onCancel={() => setEditing(false)}
              onSave={(text, retained, drafts) => onUpdate(todo.id, text, retained, drafts)}
              onPreviewImage={onPreviewImage}
              onWarning={onWarning}
            />
          ) : (
            <>
              <div className="flex min-h-6 flex-wrap items-center gap-1.5 text-meta text-zinc-400">
                <ProjectTag
                  todo={todo}
                  needs={needs}
                  canRetryRoute={canRetryRoute}
                  projects={projects}
                  onAssign={onAssign}
                  onRetryRoute={onRetryRoute}
                />
                {plan && plan.refs.length > 0 && (
                  <span className="inline-flex min-w-0 items-center gap-1">
                    {plan.refs.slice(0, 4).map((ref) => (
                      <button
                        key={ref.taskId}
                        type="button"
                        onClick={() => onJumpToTask(ref)}
                        title={ref.done ? `查看已完成任务 #${ref.number}` : `定位任务 #${ref.number}`}
                        className={cn(
                          'inline-flex h-5 items-center rounded-md px-1.5 text-meta font-semibold tabular-nums transition-colors',
                          ref.done
                            ? 'bg-emerald-50 text-emerald-700 hover:bg-emerald-100/80'
                            : 'bg-zinc-100 text-zinc-700 hover:bg-zinc-200/80 hover:text-ink',
                        )}
                      >
                        #{ref.number}
                      </button>
                    ))}
                  </span>
                )}
                {(!plan || plan.refs.length === 0) && (todo.targetTaskIds?.length ?? 0) > 0 && (
                  <span className="inline-flex min-w-0 items-center gap-1">
                    {todo.targetTaskIds!.slice(0, 3).map((tid) => {
                      const ref = taskRefById?.get(tid);
                      return (
                        <button
                          key={tid}
                          type="button"
                          onClick={() => ref && onJumpToTask(ref)}
                          disabled={!ref}
                          title={ref ? `定向调整任务 #${ref.number}` : '定向任务调整'}
                          className="inline-flex h-5 items-center rounded-md border border-sky-200/80 bg-sky-50 px-1.5 text-meta font-semibold tabular-nums text-sky-700 transition-colors hover:bg-sky-100/70 disabled:opacity-70"
                        >
                          {ref ? `@#${ref.number}` : '@调整'}
                        </button>
                      );
                    })}
                  </span>
                )}
                {plan?.hasQuestion && (
                  <span className="inline-flex h-5 items-center gap-1 rounded-full border border-amber-200/80 bg-amber-50 px-2 text-meta font-medium text-amber-800">
                    <span className="size-1.5 rounded-full bg-amber-500" />
                    待澄清
                  </span>
                )}

                <div className="ml-auto flex items-center gap-1">
                  <span className="tabular-nums text-zinc-400">{formatClock(todo.createdAt)}</span>
                  <div className="flex items-center opacity-0 transition-opacity duration-150 group-hover/item:opacity-100 group-focus-within/item:opacity-100 has-[[data-state=open]]:opacity-100">
                    <DropdownMenu>
                      <DropdownMenuTrigger
                        className={buttonVariants({ variant: 'ghost', size: 'icon-xs', className: 'data-[state=open]:bg-zinc-950/[0.06]' })}
                        aria-label="更多"
                      >
                        <Ellipsis />
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem onSelect={() => setEditing(true)}>
                          <Pencil />
                          编辑
                        </DropdownMenuItem>
                        {!isToday && (
                          <DropdownMenuItem onSelect={() => void exitThen(() => onMove(todo.id, 'today'))}>
                            <ArrowRightLeft />
                            移至今日
                          </DropdownMenuItem>
                        )}
                        {!isTomorrow && (
                          <DropdownMenuItem onSelect={() => void exitThen(() => onMove(todo.id, 'tomorrow'))}>
                            <ArrowRightLeft />
                            移至明日
                          </DropdownMenuItem>
                        )}
                        {canRetryRoute && (
                          <DropdownMenuItem onSelect={() => void onRetryRoute(todo.id)}>
                            <RefreshCw />
                            重新识别项目
                          </DropdownMenuItem>
                        )}
                        <DropdownMenuSeparator />
                        <DropdownMenuItem destructive onSelect={() => void exitThen(() => onDelete(todo.id))}>
                          <Trash2 />
                          删除
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </div>
              </div>

              {todo.text && <MaterialBody text={todo.text} onEdit={() => setEditing(true)} />}

              {todo.images.length > 0 && (
                <div className={cn('flex flex-wrap gap-1.5', todo.text ? 'mt-2.5' : 'mt-1.5')}>
                  {todo.images.map((img, i) => (
                    <ScreenshotThumb
                      key={img.id}
                      image={img}
                      size="md"
                      onClick={(src) => onPreviewImage(src, `${formatClock(todo.createdAt)} 截图 ${i + 1}`)}
                    />
                  ))}
                </div>
              )}

              {candidates.length > 0 && (
                <div className="mt-3 flex flex-wrap items-center gap-1.5">
                  <span className="mr-0.5 text-meta text-zinc-400">归入</span>
                  {candidates.map((c) => (
                    <Button
                      key={c.projectId}
                      size="xs"
                      variant="secondary"
                      title={c.reason}
                      onClick={() => void onAssign(todo.id, c.projectId)}
                    >
                      {c.projectName}
                    </Button>
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </li>
  );
});

const COLLAPSED_TEXT_PX = 136;

/** Long material text with smooth measured max-height expand/collapse and blur label switch. */
function MaterialBody({ text, onEdit }: { text: string; onEdit: () => void }) {
  const textRef = useRef<HTMLParagraphElement | null>(null);
  const [fullHeight, setFullHeight] = useState(0);
  const [expanded, setExpanded] = useState(false);

  useLayoutEffect(() => {
    const el = textRef.current;
    if (!el) return;
    const measure = () => setFullHeight(el.scrollHeight);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [text]);

  const overflowing = fullHeight > COLLAPSED_TEXT_PX + 12;
  const maxHeight = overflowing ? (expanded ? fullHeight : COLLAPSED_TEXT_PX) : undefined;

  return (
    <div className="mt-2">
      <div
        className="relative overflow-hidden transition-[max-height] duration-400 ease-out-quint"
        style={{ maxHeight }}
      >
        <p
          ref={textRef}
          onDoubleClick={onEdit}
          className="whitespace-pre-wrap break-words text-body leading-[1.65] text-zinc-900"
        >
          {text}
        </p>
        {overflowing && (
          <div
            aria-hidden
            className={cn(
              'pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-linear-to-t from-white from-15% to-white/0 transition-opacity duration-300 ease-out-quint',
              expanded ? 'opacity-0' : 'opacity-100',
            )}
          />
        )}
      </div>
      {overflowing && (
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="mt-1.5 inline-flex items-center gap-0.5 text-meta font-medium text-zinc-500 outline-none transition-colors hover:text-ink focus-visible:text-ink"
        >
          <span key={expanded ? 'less' : 'more'} className="inline-block animate-text-blur">
            {expanded ? '收起' : '展开'}
          </span>
          <ChevronDown
            className={cn('size-3.5 transition-transform duration-300 ease-out-quint', expanded && 'rotate-180')}
          />
        </button>
      )}
    </div>
  );
}

function ProjectTag({
  todo,
  needs,
  canRetryRoute,
  projects,
  onAssign,
  onRetryRoute,
}: {
  todo: TodoItem;
  needs: boolean;
  canRetryRoute: boolean;
  projects: Project[];
  onAssign: MaterialHandlers['onAssign'];
  onRetryRoute: MaterialHandlers['onRetryRoute'];
}) {
  const [open, setOpen] = useState(false);
  const [alias, setAlias] = useState('');
  const [busy, setBusy] = useState(false);

  if (todo.assignmentStatus === 'routing') {
    return (
      <span className="inline-flex h-6 items-center gap-1.5 text-zinc-400">
        <Spinner className="size-3" />
        识别项目中
      </span>
    );
  }

  const project = projects.find((p) => p.id === todo.projectId);
  const reasonText = formatRouteReason(todo.routeReason);

  const assign = async (projectId: string) => {
    setBusy(true);
    const ok = await onAssign(todo.id, projectId, alias.trim());
    setBusy(false);
    if (ok) {
      setAlias('');
      setOpen(false);
    }
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        title={reasonText || '点击切换所属项目'}
        className={cn(
          'inline-flex h-5 min-w-0 max-w-[180px] items-center gap-1 rounded-md border px-2 text-meta font-medium outline-none transition-colors duration-150',
          'focus-visible:outline-2 focus-visible:outline-zinc-950/20',
          needs || !project
            ? 'border-amber-200/80 bg-amber-50 text-amber-800 hover:bg-amber-100/70 data-[state=open]:bg-amber-100/80'
            : 'border-zinc-200/80 bg-zinc-100/80 text-zinc-800 hover:border-zinc-300 hover:bg-zinc-200/60 data-[state=open]:bg-zinc-200/70',
        )}
      >
        {needs || !project ? (
          <span key="needs" className="inline-flex items-center gap-1.5 animate-text-blur">
            <span className="size-1.5 shrink-0 rounded-full bg-amber-500" />
            <span>待选项目</span>
          </span>
        ) : (
          <span key={`${project.id}:${todo.assignmentStatus}`} className="inline-flex min-w-0 items-center gap-1.5 animate-text-blur">
            <span className="truncate font-semibold">{project.name}</span>
            {todo.assignmentStatus === 'auto_assigned' && <span className="shrink-0 font-normal text-zinc-500">自动</span>}
          </span>
        )}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-[272px] p-1.5">
        <div className="flex items-center justify-between px-2 pb-1 pt-0.5">
          <span className="text-meta text-zinc-400">所属项目</span>
          {canRetryRoute && (
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                void onRetryRoute(todo.id);
              }}
              className="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-meta text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-ink"
            >
              <RefreshCw className="size-3" />
              重新识别
            </button>
          )}
        </div>
        {reasonText && <p className="mx-2 mb-1.5 line-clamp-3 text-meta text-zinc-500">{reasonText}</p>}
        {projects.length === 0 ? (
          <p className="px-2 pb-2 pt-1 text-ui text-zinc-400">还没有项目</p>
        ) : (
          <ul className="max-h-[240px] overflow-y-auto">
            {projects.map((p) => {
              const cand = todo.routeCandidates?.find((c) => c.projectId === p.id);
              const current = !needs && p.id === todo.projectId;
              return (
                <li key={p.id}>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void assign(p.id)}
                    className="flex h-8 w-full items-center gap-2 rounded-lg px-2 text-left text-ui text-zinc-800 outline-none transition-colors hover:bg-zinc-100 focus-visible:bg-zinc-100 disabled:opacity-50"
                  >
                    <span className="min-w-0 flex-1 truncate">{p.name}</span>
                    {cand && !current && (
                      <span className="text-meta tabular-nums text-zinc-400">{Math.round(cand.confidence * 100)}%</span>
                    )}
                    {current && <Check className="size-3.5 text-ink" />}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        {projects.length > 0 && (
          <div className="mt-1 border-t border-zinc-100 px-0.5 pt-1.5">
            <Input
              value={alias}
              onChange={(e) => setAlias(e.target.value)}
              placeholder="记住别名（可选）"
              className="h-8 text-ui shadow-none"
            />
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}

export function RemovableThumb({ onRemove, children }: { onRemove: () => void; children: ReactNode }) {
  return (
    <div className="group/thumb relative animate-in fade-in-0 zoom-in-95 duration-200">
      {children}
      <button
        type="button"
        onClick={onRemove}
        aria-label="移除"
        className="absolute -right-1.5 -top-1.5 flex size-[18px] items-center justify-center rounded-full bg-ink text-white opacity-0 shadow-sm ring-2 ring-white transition-opacity duration-150 group-hover/thumb:opacity-100 focus-visible:opacity-100"
      >
        <X className="size-3 [stroke-width:2.5]" />
      </button>
    </div>
  );
}

function MaterialEditor({
  todo,
  onCancel,
  onSave,
  onPreviewImage,
  onWarning,
}: {
  todo: TodoItem;
  onCancel: () => void;
  onSave: (text: string, retained: string[], drafts: PendingImageDraft[]) => Promise<boolean>;
  onPreviewImage: (src: string, caption?: string) => void;
  onWarning: (message: string) => void;
}) {
  const [text, setText] = useState(todo.text);
  const [retained, setRetained] = useState<string[]>(() => todo.images.map((im) => im.id));
  const [drafts, setDrafts] = useState<PendingImageDraft[]>([]);
  const [saving, setSaving] = useState(false);
  const ref = useRef<HTMLTextAreaElement | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const draftsRef = useRef(drafts);
  draftsRef.current = drafts;
  useAutosize(ref, text, 3, 12);

  useEffect(() => () => revokeDraftUrls(draftsRef.current), []);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }, []);

  const addFiles = async (files: Iterable<File>) => {
    const { drafts: next, warnings } = await filesToPendingDrafts(files);
    if (warnings.length > 0) onWarning(warnings[0]);
    if (next.length > 0) {
      setDrafts((prev) => {
        const limit = Math.max(0, MAX_IMAGES - retained.length);
        const combined = [...prev, ...next];
        if (combined.length > limit) {
          revokeDraftUrls(combined.slice(limit));
          return combined.slice(0, limit);
        }
        return combined;
      });
    }
  };

  const save = async () => {
    if (!text.trim() && retained.length === 0 && drafts.length === 0) {
      onWarning('内容不能为空');
      return;
    }
    setSaving(true);
    const ok = await onSave(text, retained, drafts);
    setSaving(false);
    if (ok) onCancel();
  };

  const kept = todo.images.filter((im) => retained.includes(im.id));

  return (
    <div className="rounded-xl border border-zinc-300 bg-white shadow-[0_0_0_4px_rgb(9_9_11/0.04)] animate-blur-in">
      <textarea
        ref={ref}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onPaste={(e) => {
          const imgs = extractClipboardImageFiles(e.clipboardData);
          if (imgs.length > 0) {
            if (!e.clipboardData.getData('text/plain')) e.preventDefault();
            void addFiles(imgs);
          }
        }}
        onKeyDown={(e) => {
          if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
            e.preventDefault();
            void save();
          } else if (e.key === 'Escape') {
            e.preventDefault();
            onCancel();
          }
        }}
        className="block w-full resize-none bg-transparent px-3.5 pt-3 text-body leading-[1.6] text-ink outline-none"
      />
      {(kept.length > 0 || drafts.length > 0) && (
        <div className="flex flex-wrap gap-2 px-3.5 pb-1 pt-2">
          {kept.map((im) => (
            <RemovableThumb key={im.id} onRemove={() => setRetained((prev) => prev.filter((id) => id !== im.id))}>
              <ScreenshotThumb image={im} size="md" onClick={(src) => onPreviewImage(src)} />
            </RemovableThumb>
          ))}
          {drafts.map((d) => (
            <RemovableThumb
              key={d.id}
              onRemove={() => {
                revokeDraftUrl(d);
                setDrafts((prev) => prev.filter((x) => x.id !== d.id));
              }}
            >
              <img src={d.previewUrl} alt={d.name} className="size-14 rounded-lg border border-hairline object-cover" />
            </RemovableThumb>
          ))}
        </div>
      )}
      <div className="flex items-center gap-1 px-2 pb-2 pt-1.5">
        <input
          ref={fileRef}
          type="file"
          accept="image/png,image/jpeg,image/gif"
          multiple
          hidden
          onChange={(e) => {
            if (e.target.files?.length) {
              void addFiles(Array.from(e.target.files));
              e.target.value = '';
            }
          }}
        />
        <Button variant="ghost" size="sm" onClick={() => fileRef.current?.click()}>
          <ImagePlus />
          添加截图
        </Button>
        <span className="ml-auto mr-1.5 text-meta text-zinc-400">⌘↩</span>
        <Button variant="ghost" size="sm" onClick={onCancel}>
          取消
        </Button>
        <Button variant="primary" size="sm" disabled={saving} onClick={() => void save()}>
          {saving && <Spinner />}
          保存
        </Button>
      </div>
    </div>
  );
}

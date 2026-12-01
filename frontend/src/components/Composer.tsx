import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react';
import { AtSign, ImagePlus, MessageCircleQuestion, RotateCw, Square, X } from 'lucide-react';
import { formatStageLabel } from '../lib/errors';
import { useAutosize } from '../lib/hooks';
import { extractClipboardImageFiles, filesToPendingDrafts, revokeDraftUrl, revokeDraftUrls } from '../lib/images';
import { cn } from '../lib/utils';
import type { MentionTaskOption, PendingImageDraft } from '../types';
import { RemovableThumb } from './MaterialItem';
import { Button } from './ui/button';
import { Spinner } from './ui/spinner';

export interface ComposerQAStatus {
  itemId?: string;
  stage?: string;
  detail?: string;
  stepCount?: number;
  filesRead?: number;
  waitingForTitle?: string;
}

export interface ComposerHandle {
  addFiles: (files: Iterable<File>) => void;
  focus: () => void;
  prefillText: (nextText: string) => void;
}

interface Props {
  /** Suspend the window-level ⌘V listener while a dialog is open. */
  captureDisabled: boolean;
  /** Viewed date label shown as a subtle context hint (synced with the top date bar). */
  targetDateLabel: string;
  /** When scoped to a specific project, captures directly into it instead of auto-routing. */
  scopedProjectName?: string;
  /** Unfinished tasks available for @#n mention on the currently viewed date. */
  mentionTasks: MentionTaskOption[];
  /** Numbers of completed tasks on the currently viewed date (used to explain why they cannot be targeted). */
  completedNumbers: ReadonlySet<number>;
  /** Currently selected target unfinished task(s) for Q&A or adjustment. */
  selectedTasks: MentionTaskOption[];
  onSelectedTasksChange: (next: MentionTaskOption[]) => void;
  askingTask: boolean;
  qaStatus?: ComposerQAStatus | null;
  onCancelQA?: (itemId: string) => void;
  onSubmit: (payload: { text: string; drafts: PendingImageDraft[] }) => Promise<boolean>;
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
  onWarning: (message: string) => void;
}

const MAX_IMAGES = 16;

interface MentionTrigger {
  start: number;
  end: number;
  query: string;
}

function detectMentionTrigger(text: string, caret: number): MentionTrigger | null {
  const before = text.slice(0, caret);
  const match = /(^|[\s，,。；;、])@(#?[^\s@]*)$/.exec(before);
  if (!match) return null;
  const start = caret - match[2].length - 1;
  return { start, end: caret, query: match[2].replace(/^#/, '') };
}

/** Inline capture + @#n task mention composer for targeted Q&A and task regeneration. */
export const Composer = forwardRef<ComposerHandle, Props>(function Composer(
  {
    captureDisabled,
    targetDateLabel,
    scopedProjectName,
    mentionTasks,
    completedNumbers,
    selectedTasks,
    onSelectedTasksChange,
    askingTask,
    qaStatus,
    onCancelQA,
    onSubmit,
    onAskTasks,
    onAdjustTasks,
    onWarning,
  },
  ref,
) {
  const [text, setText] = useState('');
  const [drafts, setDrafts] = useState<PendingImageDraft[]>([]);
  const [submitting, setSubmitting] = useState<'add' | 'ask' | 'adjust' | null>(null);
  const [shaking, setShaking] = useState(false);
  const [mentionTrigger, setMentionTrigger] = useState<MentionTrigger | null>(null);
  const [mentionIndex, setMentionIndex] = useState(0);

  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const draftsRef = useRef(drafts);
  draftsRef.current = drafts;
  useAutosize(textareaRef, text, 2, 8);

  useEffect(() => () => revokeDraftUrls(draftsRef.current), []);

  const appendFiles = useCallback(
    async (files: Iterable<File>) => {
      const { drafts: next, warnings } = await filesToPendingDrafts(files);
      if (warnings.length > 0) onWarning(warnings[0]);
      if (next.length === 0) return;
      setDrafts((prev) => {
        const combined = [...prev, ...next];
        if (combined.length > MAX_IMAGES) {
          onWarning(`最多 ${MAX_IMAGES} 张截图`);
          revokeDraftUrls(combined.slice(MAX_IMAGES));
          return combined.slice(0, MAX_IMAGES);
        }
        return combined;
      });
    },
    [onWarning],
  );

  useImperativeHandle(
    ref,
    () => ({
      addFiles: (files) => void appendFiles(files),
      focus: () => textareaRef.current?.focus(),
      prefillText: (nextText: string) => {
        setText(nextText);
        setMentionTrigger(null);
        window.requestAnimationFrame(() => {
          const el = textareaRef.current;
          if (!el) return;
          el.focus();
          el.setSelectionRange(nextText.length, nextText.length);
        });
      },
    }),
    [appendFiles],
  );

  // ⌘V anywhere in the window drops screenshots into the composer.
  useEffect(() => {
    if (captureDisabled) return;
    const onPaste = (e: ClipboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target === textareaRef.current) return;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      const images = extractClipboardImageFiles(e.clipboardData);
      if (images.length > 0) {
        e.preventDefault();
        void appendFiles(images);
        textareaRef.current?.focus();
      }
    };
    window.addEventListener('paste', onPaste);
    return () => window.removeEventListener('paste', onPaste);
  }, [captureDisabled, appendFiles]);

  const selectedIds = useMemo(() => new Set(selectedTasks.map((t) => t.id)), [selectedTasks]);
  const lockedProjectId = selectedTasks[0]?.projectId ?? null;
  const distinctProjects = useMemo(() => new Set(mentionTasks.map((t) => t.projectId)).size, [mentionTasks]);

  const mentionCandidates = useMemo(() => {
    if (!mentionTrigger) return [];
    const q = mentionTrigger.query.trim().toLowerCase();
    return mentionTasks.filter((t) => {
      if (selectedIds.has(t.id)) return false;
      if (lockedProjectId && t.projectId !== lockedProjectId) return false;
      if (!q) return true;
      return (
        String(t.number).startsWith(q) ||
        `#${t.number}`.includes(q) ||
        t.title.toLowerCase().includes(q) ||
        t.projectName.toLowerCase().includes(q)
      );
    });
  }, [mentionTrigger, mentionTasks, selectedIds, lockedProjectId]);

  useEffect(() => {
    setMentionIndex(0);
  }, [mentionTrigger?.query, mentionCandidates.length]);

  const pickMention = useCallback(
    (option: MentionTaskOption) => {
      if (mentionTrigger) {
        const before = text.slice(0, mentionTrigger.start);
        const after = text.slice(mentionTrigger.end);
        const nextText = (before + after).replace(/^\s+/, '');
        setText(nextText);
        setMentionTrigger(null);
        window.requestAnimationFrame(() => {
          const el = textareaRef.current;
          if (!el) return;
          el.focus();
          const pos = Math.min(before.length, nextText.length);
          el.setSelectionRange(pos, pos);
        });
      }
      if (!selectedTasks.some((t) => t.id === option.id)) {
        onSelectedTasksChange([...selectedTasks, option]);
      }
    },
    [mentionTrigger, text, selectedTasks, onSelectedTasksChange],
  );

  const openManualMentionPicker = () => {
    if (mentionTasks.length === 0) {
      onWarning('当前日期没有可调整的未完成任务');
      return;
    }
    const el = textareaRef.current;
    const prefix = text.length > 0 && !/\s$/.test(text) ? `${text} @#` : `${text}@#`;
    setText(prefix);
    setMentionTrigger({ start: prefix.length - 2, end: prefix.length, query: '' });
    window.requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(prefix.length, prefix.length);
    });
  };

  /** Resolve explicit pills PLUS any inline `@#n` tokens typed directly in text. */
  const resolveTargetsFromInput = (): { targets: MentionTaskOption[]; cleanedText: string } | null => {
    const picked = [...selectedTasks];
    const pickedIds = new Set(picked.map((t) => t.id));
    let projectId = picked[0]?.projectId ?? null;
    const raw = text.trim();
    const tokenRe = /@#(\d+)/g;
    let m: RegExpExecArray | null;
    const matchedNums: number[] = [];
    while ((m = tokenRe.exec(raw)) !== null) {
      matchedNums.push(Number(m[1]));
    }
    for (const num of matchedNums) {
      const candidates = mentionTasks.filter(
        (t) => t.number === num && (!projectId || t.projectId === projectId),
      );
      if (candidates.length === 0) {
        if (completedNumbers.has(num)) {
          onWarning(`#${num} 已完成，仅支持对未完成任务进行问答或调整`);
          return null;
        }
        onWarning(`当前未找到未完成任务 #${num}`);
        return null;
      }
      if (candidates.length > 1) {
        onWarning(`多个项目存在 #${num}，请从 @ 列表点选具体任务`);
        return null;
      }
      const chosen = candidates[0];
      if (!projectId) projectId = chosen.projectId;
      if (chosen.projectId !== projectId) {
        onWarning('单次问答或调整仅支持选择同一项目的未完成任务');
        return null;
      }
      if (!pickedIds.has(chosen.id)) {
        pickedIds.add(chosen.id);
        picked.push(chosen);
      }
    }
    const cleanedText = raw.replace(/(^|\s)@#\d+(?=\s|$|[，,。；;：:])/g, '$1').trim();
    return { targets: picked, cleanedText };
  };

  const empty = !text.trim() && drafts.length === 0;
  const busy = submitting !== null || askingTask;
  const hasTargets = selectedTasks.length > 0;

  const clearComposer = () => {
    revokeDraftUrls(drafts);
    setText('');
    setDrafts([]);
    setMentionTrigger(null);
    onSelectedTasksChange([]);
    textareaRef.current?.focus();
  };

  const shakeEmpty = () => {
    setShaking(false);
    requestAnimationFrame(() => setShaking(true));
    textareaRef.current?.focus();
  };

  const submitNormal = async () => {
    if (busy) return;
    if (empty) {
      shakeEmpty();
      return;
    }
    const resolved = resolveTargetsFromInput();
    if (!resolved) return;
    if (resolved.targets.length > 0) {
      await runTargeted('ask', resolved.targets, resolved.cleanedText);
      return;
    }
    setSubmitting('add');
    const ok = await onSubmit({ text: text.trim(), drafts });
    setSubmitting(null);
    if (ok) {
      clearComposer();
    }
  };

  const runTargeted = async (
    mode: 'ask' | 'adjust',
    explicitTargets?: MentionTaskOption[],
    explicitText?: string,
  ) => {
    if (busy) return;
    if (empty) {
      shakeEmpty();
      return;
    }
    const resolved = explicitTargets
      ? { targets: explicitTargets, cleanedText: explicitText ?? text.trim() }
      : resolveTargetsFromInput();
    if (!resolved) return;
    if (resolved.targets.length === 0) {
      onWarning('请先通过 @# 选择未完成任务');
      return;
    }
    const content = resolved.cleanedText;
    if (!content && drafts.length === 0) {
      onWarning(mode === 'ask' ? '请输入要提问的内容' : '请输入要调整的内容或粘贴截图');
      textareaRef.current?.focus();
      return;
    }
    const projectId = resolved.targets[0].projectId;
    const taskIds = resolved.targets.map((t) => t.id);
    setSubmitting(mode);
    const ok =
      mode === 'ask'
        ? await onAskTasks({ projectId, taskIds, question: content, drafts })
        : await onAdjustTasks({ projectId, taskIds, text: content, drafts });
    setSubmitting(null);
    if (ok) {
      clearComposer();
    }
  };

  const targetSummary = hasTargets
    ? `${selectedTasks.map((t) => `@#${t.number}`).join(' ')} · ${selectedTasks[0].projectName}`
    : scopedProjectName
      ? `${targetDateLabel} · ${scopedProjectName}`
      : `${targetDateLabel} · 自动归类`;

  return (
    <div className="relative">
      <div
        onAnimationEnd={(e) => {
          if (e.target === e.currentTarget) setShaking(false);
        }}
        className={cn(
          'rounded-xl border shadow-card transition-[border-color,box-shadow,background-color] duration-200',
          hasTargets
            ? 'border-zinc-300/80 bg-white focus-within:border-zinc-400 focus-within:shadow-[0_0_0_4px_rgb(15_23_42/0.05),0_1px_2px_rgb(15_23_42/0.05)]'
            : 'border-zinc-200/90 bg-subtle/60 focus-within:border-zinc-300 focus-within:bg-white focus-within:shadow-[0_0_0_4px_rgb(15_23_42/0.04),0_1px_2px_rgb(15_23_42/0.05)]',
          shaking && 'animate-shake',
        )}
      >
        {hasTargets && (
          <div className="flex flex-wrap items-center gap-1.5 border-b border-zinc-100 bg-zinc-50/45 px-3 py-2">
            {selectedTasks.map((t) => (
              <span
                key={t.id}
                className="inline-flex max-w-full items-center gap-1 rounded-lg border border-zinc-200/85 bg-white px-2 py-0.5 text-meta font-medium text-zinc-800 shadow-[0_1px_1px_rgb(15_23_42/0.03)]"
              >
                <span className="shrink-0 font-semibold tabular-nums text-zinc-700">@#{t.number}</span>
                <span className="truncate">{t.title}</span>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => onSelectedTasksChange(selectedTasks.filter((x) => x.id !== t.id))}
                  aria-label={`移除 #${t.number}`}
                  className="ml-0.5 shrink-0 rounded text-zinc-400 transition-colors hover:text-zinc-700"
                >
                  <X className="size-3" />
                </button>
              </span>
            ))}
          </div>
        )}

        <textarea
          ref={textareaRef}
          value={text}
          disabled={busy}
          onChange={(e) => {
            const val = e.target.value;
            setText(val);
            const caret = e.target.selectionStart ?? val.length;
            setMentionTrigger(detectMentionTrigger(val, caret));
          }}
          onSelect={(e) => {
            const el = e.currentTarget;
            setMentionTrigger(detectMentionTrigger(el.value, el.selectionStart ?? el.value.length));
          }}
          onPaste={(e) => {
            const images = extractClipboardImageFiles(e.clipboardData);
            if (images.length > 0) {
              if (!e.clipboardData.getData('text/plain')) e.preventDefault();
              void appendFiles(images);
            }
          }}
          onKeyDown={(e) => {
            if (mentionTrigger && mentionCandidates.length > 0) {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setMentionIndex((i) => (i + 1) % mentionCandidates.length);
                return;
              }
              if (e.key === 'ArrowUp') {
                e.preventDefault();
                setMentionIndex((i) => (i - 1 + mentionCandidates.length) % mentionCandidates.length);
                return;
              }
              if (e.key === 'Enter' || e.key === 'Tab') {
                e.preventDefault();
                pickMention(mentionCandidates[mentionIndex] ?? mentionCandidates[0]);
                return;
              }
              if (e.key === 'Escape') {
                e.preventDefault();
                setMentionTrigger(null);
                return;
              }
            } else if (e.key === 'Escape' && mentionTrigger) {
              e.preventDefault();
              setMentionTrigger(null);
              return;
            }
            if (e.key === 'Backspace' && text === '' && hasTargets) {
              e.preventDefault();
              onSelectedTasksChange(selectedTasks.slice(0, -1));
              return;
            }
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
              e.preventDefault();
              if (hasTargets) {
                void runTargeted('ask');
              } else {
                void submitNormal();
              }
            }
          }}
          placeholder={
            hasTargets
              ? `对 ${selectedTasks.map((t) => `#${t.number}`).join('、')} 提问，或写下调整要求后点「重新生成」…`
              : mentionTasks.length > 0
                ? `粘贴聊天记录或截图，输入 @# 可对未完成任务问答或调整…`
                : `粘贴聊天记录或截图，存入${targetDateLabel}…`
          }
          className="block w-full resize-none bg-transparent px-3.5 pt-3 text-body leading-[1.6] text-ink outline-none placeholder:text-zinc-400 disabled:opacity-60"
        />

        {drafts.length > 0 && (
          <div className="flex flex-wrap gap-2 px-3.5 pb-1 pt-2">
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

        {askingTask && (
          <div className="mx-3 mb-1.5 mt-1 flex items-center gap-2 rounded-lg border border-zinc-200/80 bg-zinc-50/85 px-2.5 py-1.5 text-[12px] text-zinc-700 animate-blur-in">
            <Spinner className="size-3.5 shrink-0 text-ink" />
            <span className="min-w-0 flex-1 truncate" title={qaStatus?.detail || qaStatus?.waitingForTitle}>
              {qaStatus?.waitingForTitle
                ? `排队中 · 等待「${qaStatus.waitingForTitle}」完成后回答…`
                : qaStatus?.detail
                  ? `${qaStatus.stage ? `${formatStageLabel(qaStatus.stage)} · ` : ''}${qaStatus.detail}`
                  : '正在结合项目代码库回答任务问题…'}
            </span>
            {qaStatus?.stepCount ? (
              <span className="shrink-0 text-[11px] tabular-nums text-zinc-400">
                {qaStatus.stepCount} 步
              </span>
            ) : null}
            {qaStatus?.itemId && onCancelQA && (
              <Button
                size="xs"
                variant="ghost"
                className="h-5 px-1.5 text-[11px] text-zinc-500 hover:text-ink"
                onClick={() => onCancelQA(qaStatus.itemId!)}
              >
                <Square className="size-2! fill-current" />
                停止
              </Button>
            )}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-1.5 px-2.5 pb-2.5 pt-1.5">
          <input
            ref={fileRef}
            type="file"
            accept="image/png,image/jpeg,image/gif"
            multiple
            hidden
            onChange={(e) => {
              if (e.target.files?.length) {
                void appendFiles(Array.from(e.target.files));
                e.target.value = '';
              }
            }}
          />
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={busy}
            onClick={() => fileRef.current?.click()}
            title="添加截图"
            aria-label="添加截图"
          >
            <ImagePlus className="size-4!" />
          </Button>
          {mentionTasks.length > 0 && (
            <Button
              variant="ghost"
              size="icon-sm"
              disabled={busy}
              onClick={openManualMentionPicker}
              title="选择未完成任务（@#n）进行问答或调整"
              aria-label="引用未完成任务"
              className={cn(hasTargets && 'text-zinc-600 hover:text-zinc-700')}
            >
              <AtSign className="size-4!" />
            </Button>
          )}
          <span
            key={targetSummary}
            className="min-w-0 flex-1 truncate text-meta text-zinc-400 animate-text-blur"
            title={targetSummary}
          >
            {targetSummary}
          </span>
          {hasTargets ? (
            <div className="flex shrink-0 items-center gap-1.5">
              <Button
                variant="primary"
                size="sm"
                disabled={empty || busy}
                onClick={() => void runTargeted('ask')}
                title="仅回答，不修改任务（⌘↩）"
              >
                {submitting === 'ask' || askingTask ? <Spinner /> : <MessageCircleQuestion />}
                提问
              </Button>
              <Button
                variant="secondary"
                size="sm"
                disabled={empty || busy}
                onClick={() => void runTargeted('adjust')}
                title="替换所选任务，必要时更新关联任务。新版不继承旧澄清。"
              >
                {submitting === 'adjust' ? <Spinner /> : <RotateCw />}
                重新生成
              </Button>
            </div>
          ) : (
            <>
              <span className="text-meta text-zinc-400">⌘↩</span>
              <Button
                variant="primary"
                size="sm"
                disabled={empty || busy}
                onClick={() => void submitNormal()}
                className="min-w-[60px]"
              >
                {submitting === 'add' ? <Spinner /> : '添加'}
              </Button>
            </>
          )}
        </div>
      </div>

      {mentionTrigger && (
        <div
          role="listbox"
          aria-label="选择未完成任务"
          className="absolute inset-x-0 top-full z-30 mt-1.5 overflow-hidden rounded-xl border border-hairline bg-white shadow-pop animate-pop-in"
        >
          <div className="flex items-center justify-between border-b border-zinc-100 bg-subtle px-3 py-1.5 text-meta text-zinc-500">
            <span>选择未完成任务</span>
            <span className="text-zinc-400">↑↓ 选择 · 回车确认</span>
          </div>
          {mentionCandidates.length === 0 ? (
            <p className="px-3.5 py-3 text-ui text-zinc-400">
              {mentionTasks.length === 0
                ? '当前没有可调整的未完成任务'
                : '没有匹配的未完成任务（已完成任务不支持 @ 调整）'}
            </p>
          ) : (
            <ul className="max-h-[240px] divide-y divide-zinc-100 overflow-y-auto py-1">
              {mentionCandidates.map((opt, idx) => {
                const active = idx === mentionIndex;
                return (
                  <li key={opt.id}>
                    <button
                      type="button"
                      role="option"
                      aria-selected={active}
                      onMouseEnter={() => setMentionIndex(idx)}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        pickMention(opt);
                      }}
                      className={cn(
                        'flex w-full items-center gap-2 px-3 py-2 text-left text-ui transition-colors',
                        active ? 'bg-zinc-50/80 text-ink' : 'text-zinc-700 hover:bg-subtle',
                      )}
                    >
                      <span
                        className={cn(
                          'inline-flex h-5 shrink-0 items-center rounded-md px-1.5 text-meta font-semibold tabular-nums',
                          active ? 'bg-ink text-white' : 'bg-zinc-100 text-zinc-700',
                        )}
                      >
                        #{opt.number}
                      </span>
                      <span className="min-w-0 flex-1 truncate font-medium">{opt.title}</span>
                      {opt.blocked && (
                        <span className="shrink-0 rounded-full border border-amber-200/80 bg-amber-50 px-1.5 py-0 text-meta text-amber-800">
                          待澄清
                        </span>
                      )}
                      {distinctProjects > 1 && (
                        <span className="shrink-0 rounded bg-zinc-100 px-1.5 py-0.5 text-meta text-zinc-500">
                          {opt.projectName}
                        </span>
                      )}
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}
    </div>
  );
});

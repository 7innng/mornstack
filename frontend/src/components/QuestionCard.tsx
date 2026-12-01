import { useEffect, useMemo, useRef, useState } from 'react';
import { Check, FileCode2, ImagePlus, MessageSquareReply, Pencil, RotateCw, Trash2 } from 'lucide-react';
import { useAutosize } from '../lib/hooks';
import { extractClipboardImageFiles, filesToPendingDrafts, revokeDraftUrl, revokeDraftUrls } from '../lib/images';
import { extractQuestionOptions } from '../lib/plan';
import { cn } from '../lib/utils';
import type { PendingImageDraft, PlanQuestion, PlanTask } from '../types';
import { CopyButton } from './CopyButton';
import { RemovableThumb } from './MaterialItem';
import { Button } from './ui/button';
import { Checkbox } from './ui/checkbox';
import { Collapsible, CollapsibleContent } from './ui/collapsible';
import { Spinner } from './ui/spinner';

export interface ClarifyPayload {
  projectId: string;
  date: string;
  question: PlanQuestion;
  carriedTask?: PlanTask;
  answer: string;
  drafts: PendingImageDraft[];
  replan: boolean;
  rememberRule?: boolean;
}

interface Props {
  projectId: string;
  date: string;
  question: PlanQuestion;
  carriedTask?: PlanTask;
  running: boolean;
  embedded?: boolean;
  blocked?: Array<{ id: string; n: number }>;
  sourceTodoId?: string;
  onClarifyQuestion: (payload: ClarifyPayload) => Promise<boolean>;
  onDismiss?: (questionId: string) => Promise<boolean>;
  onRunPlan: () => void;
  onJumpToTask?: (taskId: string) => void;
  onJumpToTodo?: (todoId: string) => void;
  onWarning: (message: string) => void;
}

const MAX_CLARIFY_IMAGES = 6;
const OTHER_CHOICE = '__other__';

/** Inline clarification widget: clickable choices + "其他" custom input; task-embedded answers write directly into the prompt with zero AI rerun. */
export function QuestionCard({
  projectId,
  date,
  question: q,
  carriedTask,
  running,
  embedded = false,
  blocked = [],
  sourceTodoId,
  onClarifyQuestion,
  onDismiss,
  onRunPlan,
  onJumpToTask,
  onJumpToTodo,
  onWarning,
}: Props) {
  const options = useMemo(() => extractQuestionOptions(q), [q]);
  const hasOptions = options.length > 0;

  const [editingAnswered, setEditingAnswered] = useState(false);
  const [selectedChoice, setSelectedChoice] = useState<string | null>(null);
  const [showNoteForChoice, setShowNoteForChoice] = useState(false);
  const [openFreeform, setOpenFreeform] = useState(false);
  const [answer, setAnswer] = useState('');
  const [drafts, setDrafts] = useState<PendingImageDraft[]>([]);
  const [rememberRule, setRememberRule] = useState(false);
  const [submitting, setSubmitting] = useState<'save' | 'replan' | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const draftsRef = useRef(drafts);
  draftsRef.current = drafts;
  useAutosize(textareaRef, answer, 2, 7);

  useEffect(() => () => revokeDraftUrls(draftsRef.current), []);

  const effectiveAnswer = q.answer?.trim();
  const answered = Boolean(effectiveAnswer);
  const directToPrompt = embedded || (q.blockedTaskIds?.length ?? 0) > 0;
  const showInteractive = !answered || editingAnswered;
  const isOther = selectedChoice === OTHER_CHOICE;
  const panelOpen = showInteractive && (hasOptions ? selectedChoice !== null : openFreeform);
  const showInputBox = !hasOptions || isOther || showNoteForChoice;

  useEffect(() => {
    if (panelOpen && showInputBox) {
      const t = window.setTimeout(() => textareaRef.current?.focus(), 60);
      return () => window.clearTimeout(t);
    }
  }, [panelOpen, showInputBox]);

  const addFiles = async (files: Iterable<File>) => {
    const { drafts: next, warnings } = await filesToPendingDrafts(files);
    if (warnings.length > 0) onWarning(warnings[0]);
    if (next.length === 0) return;
    setDrafts((prev) => {
      const combined = [...prev, ...next];
      if (combined.length > MAX_CLARIFY_IMAGES) {
        onWarning(`最多 ${MAX_CLARIFY_IMAGES} 张补充截图`);
        revokeDraftUrls(combined.slice(MAX_CLARIFY_IMAGES));
        return combined.slice(0, MAX_CLARIFY_IMAGES);
      }
      return combined;
    });
  };

  const resolvedAnswer = useMemo(() => {
    const note = answer.trim();
    if (hasOptions && selectedChoice && !isOther) {
      return note ? `${selectedChoice}（${note}）` : selectedChoice;
    }
    return note;
  }, [hasOptions, selectedChoice, isOther, answer]);

  const canSubmit = resolvedAnswer.length > 0 || drafts.length > 0;

  const resetPanel = () => {
    revokeDraftUrls(draftsRef.current);
    setEditingAnswered(false);
    setSelectedChoice(null);
    setShowNoteForChoice(false);
    setOpenFreeform(false);
    setRememberRule(false);
    setAnswer('');
    setDrafts([]);
  };

  const toggleChoice = (choice: string) => {
    if (submitting) return;
    if (selectedChoice === choice) {
      setSelectedChoice(null);
      setShowNoteForChoice(false);
      return;
    }
    setSelectedChoice(choice);
    if (choice !== OTHER_CHOICE) {
      setShowNoteForChoice(false);
    }
  };

  const submit = async (replan: boolean) => {
    if (submitting || (replan && running)) return;
    if (!canSubmit) {
      onWarning('请选择选项或输入回复内容');
      textareaRef.current?.focus();
      return;
    }
    setSubmitting(replan ? 'replan' : 'save');
    const ok = await onClarifyQuestion({
      projectId,
      date,
      question: q,
      carriedTask,
      answer: resolvedAnswer,
      drafts,
      replan,
      rememberRule,
    });
    setSubmitting(null);
    if (ok) {
      resetPanel();
    }
  };

  return (
    <div
      className={cn(
        'group/q rounded-xl border border-zinc-200/80 bg-white shadow-[0_1px_2px_rgb(15_23_42/0.03)] transition-colors duration-200',
        embedded ? 'px-3.5 py-3' : 'px-4 py-3.5',
      )}
    >
      <div className="flex items-start gap-2.5">
        <div className="min-w-0 flex-1 pt-0.5">
          <p className="text-[14px] font-medium leading-[1.6] text-ink">{q.question}</p>
          {q.basis?.trim() && (
            <p className="mt-1.5 flex items-start gap-1.5 rounded-lg bg-subtle px-2.5 py-1.5 text-meta leading-[1.5] text-zinc-500 select-text">
              <FileCode2 className="mt-0.5 size-3.5 shrink-0 text-zinc-400" />
              <span className="min-w-0 break-words">已核对：{q.basis.trim()}</span>
            </p>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <CopyButton
            text={q.question}
            size="icon-sm"
            variant="ghost"
            label="复制问题"
            className="opacity-0 group-hover/q:opacity-100 focus-visible:opacity-100"
            onError={onWarning}
          />
          {!embedded && onDismiss && (
            <Button
              size="icon-sm"
              variant="ghost"
              onClick={() => void onDismiss(q.id)}
              title="忽略并移除问题"
              aria-label="忽略并移除问题"
              className="text-zinc-400 opacity-0 transition-opacity hover:text-signal group-hover/q:opacity-100 focus-visible:opacity-100"
            >
              <Trash2 />
            </Button>
          )}
          {showInteractive && !hasOptions && (
            <Button
              size="sm"
              variant={openFreeform ? 'ghost' : 'secondary'}
              onClick={() => setOpenFreeform((v) => !v)}
            >
              <MessageSquareReply />
              <span key={openFreeform ? 'close' : 'reply'} className="inline-block animate-text-blur">
                {openFreeform ? '收起' : '澄清'}
              </span>
            </Button>
          )}
        </div>
      </div>

      {answered && !editingAnswered && (
        <div className="mt-2.5 flex items-center gap-2 rounded-lg border border-emerald-200/80 bg-emerald-50/55 px-3 py-2 text-ui text-zinc-800 animate-text-blur">
          <Check className="size-3.5 shrink-0 text-emerald-600" />
          <p className="min-w-0 flex-1 whitespace-pre-wrap break-words">{effectiveAnswer}</p>
          <div className="flex shrink-0 items-center gap-1">
            <Button
              size="xs"
              variant="ghost"
              onClick={() => {
                setEditingAnswered(true);
                if (hasOptions && options.includes(effectiveAnswer ?? '')) {
                  setSelectedChoice(effectiveAnswer!);
                } else {
                  if (hasOptions) setSelectedChoice(OTHER_CHOICE);
                  setAnswer(effectiveAnswer ?? '');
                  setOpenFreeform(true);
                }
              }}
            >
              修改
            </Button>
            {!directToPrompt && (
              <Button size="xs" variant="secondary" disabled={running} onClick={onRunPlan}>
                <RotateCw />
                生成任务
              </Button>
            )}
          </div>
        </div>
      )}

      {showInteractive && hasOptions && (
        <div className="mt-2.5 flex flex-wrap items-center gap-1.5" role="radiogroup" aria-label={q.question}>
          {options.map((opt) => {
            const active = selectedChoice === opt;
            return (
              <button
                key={opt}
                type="button"
                role="radio"
                aria-checked={active}
                disabled={submitting !== null}
                onClick={() => toggleChoice(opt)}
                className={cn(
                  'inline-flex min-h-8 items-center gap-1.5 rounded-lg border px-2.5 py-1 text-left text-ui transition-colors duration-150 outline-none disabled:opacity-50',
                  'focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-zinc-950/20',
                  active
                    ? 'border-ink bg-ink font-medium text-white shadow-card'
                    : 'border-zinc-200 bg-subtle text-zinc-700 hover:border-zinc-300 hover:bg-zinc-100/80 hover:text-ink',
                )}
              >
                <span
                  className={cn(
                    'flex size-3.5 shrink-0 items-center justify-center rounded-full border transition-colors duration-150',
                    active ? 'border-white/40 bg-white text-ink' : 'border-zinc-300 bg-white',
                  )}
                >
                  {active && <Check className="size-2.5 [stroke-width:2.75]" />}
                </span>
                <span>{opt}</span>
              </button>
            );
          })}
          <button
            type="button"
            role="radio"
            aria-checked={isOther}
            disabled={submitting !== null}
            onClick={() => toggleChoice(OTHER_CHOICE)}
            className={cn(
              'inline-flex min-h-8 items-center gap-1.5 rounded-lg border border-dashed px-2.5 py-1 text-ui transition-colors duration-150 outline-none disabled:opacity-50',
              'focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-zinc-950/20',
              isOther
                ? 'border-solid border-ink bg-ink font-medium text-white shadow-card'
                : 'border-zinc-300 bg-white text-zinc-500 hover:border-zinc-400 hover:text-ink',
            )}
          >
            <Pencil className="size-3" />
            <span>其他</span>
          </button>
          {editingAnswered && (
            <Button size="xs" variant="ghost" onClick={resetPanel}>
              取消
            </Button>
          )}
        </div>
      )}

      <Collapsible open={panelOpen}>
        <CollapsibleContent>
          <div className="mt-2.5 rounded-xl border border-zinc-200 bg-subtle/80 transition-colors duration-150 focus-within:border-zinc-400 focus-within:bg-white">
            <Collapsible open={showInputBox}>
              <CollapsibleContent>
                <textarea
                  ref={textareaRef}
                  value={answer}
                  onChange={(e) => setAnswer(e.target.value)}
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
                      void submit(false);
                    } else if (e.key === 'Escape') {
                      e.preventDefault();
                      resetPanel();
                    }
                  }}
                  placeholder={
                    hasOptions && !isOther
                      ? '补充细节说明（可选），支持 ⌘V 粘贴截图…'
                      : '输入自定义回复，支持 ⌘V 粘贴截图…'
                  }
                  className="block w-full resize-none bg-transparent px-3.5 pt-2.5 text-body leading-[1.6] text-ink outline-none placeholder:text-zinc-400"
                />
              </CollapsibleContent>
            </Collapsible>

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
                    <img
                      src={d.previewUrl}
                      alt={d.name}
                      className="size-12 rounded-lg border border-hairline object-cover"
                    />
                  </RemovableThumb>
                ))}
              </div>
            )}

            <div className="flex items-center gap-1.5 px-2 py-2">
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
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={() => fileRef.current?.click()}
                title="添加截图"
                aria-label="添加截图"
              >
                <ImagePlus className="size-4!" />
              </Button>
              {hasOptions && !isOther && !showNoteForChoice && (
                <Button variant="ghost" size="sm" onClick={() => setShowNoteForChoice(true)}>
                  补充说明
                </Button>
              )}
              <label
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-md px-1.5 py-1 text-meta text-zinc-500 transition-colors hover:text-ink"
                title="同步写入项目备注，排任务时自动归类整理并跨天生效"
              >
                <Checkbox
                  checked={rememberRule}
                  onCheckedChange={(checked) => setRememberRule(checked === true)}
                />
                <span>记为项目约定</span>
              </label>
              <span className="ml-auto mr-1 text-meta text-zinc-400">{showInputBox ? '⌘↩' : ''}</span>
              {directToPrompt ? (
                <Button
                  size="sm"
                  variant="primary"
                  disabled={!canSubmit || submitting !== null}
                  onClick={() => void submit(false)}
                >
                  {submitting !== null && <Spinner />}
                  {editingAnswered ? '保存修改' : '确认澄清'}
                </Button>
              ) : (
                <>
                  <Button
                    size="sm"
                    variant="primary"
                    disabled={!canSubmit || submitting !== null}
                    onClick={() => void submit(false)}
                  >
                    {submitting === 'save' && <Spinner />}
                    保存澄清
                  </Button>
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={!canSubmit || submitting !== null || running}
                    onClick={() => void submit(true)}
                  >
                    {submitting === 'replan' && <Spinner />}
                    补充并生成
                  </Button>
                </>
              )}
            </div>
          </div>
        </CollapsibleContent>
      </Collapsible>

      {!embedded && (blocked.length > 0 || sourceTodoId) && (
        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-meta text-zinc-500">
          {blocked.length > 0 && onJumpToTask && (
            <span className="inline-flex items-center gap-1.5">
              阻塞
              {blocked.map((b) => (
                <button
                  key={b.id}
                  type="button"
                  onClick={() => onJumpToTask(b.id)}
                  className="font-medium tabular-nums text-zinc-600 underline-offset-2 hover:text-ink hover:underline"
                >
                  #{b.n}
                </button>
              ))}
            </span>
          )}
          {sourceTodoId && onJumpToTodo && (
            <button
              type="button"
              onClick={() => onJumpToTodo(sourceTodoId)}
              className="text-zinc-500 underline-offset-2 hover:text-ink hover:underline"
            >
              查看来源
            </button>
          )}
        </div>
      )}
    </div>
  );
}

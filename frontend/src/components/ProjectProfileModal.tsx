import { useEffect, useState } from 'react';
import { ChevronDown, GitPullRequest, Play, Sparkles, Square, X } from 'lucide-react';
import { api } from '../lib/api';
import { formatElapsed } from '../lib/dates';
import { formatStageLabel, parseBackendError } from '../lib/errors';
import { useNow } from '../lib/hooks';
import { cn } from '../lib/utils';
import type { Project, ProjectProfile, QueueSnapshot, Settings } from '../types';
import { Button } from './ui/button';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog';
import { Input, Textarea } from './ui/input';
import { Spinner } from './ui/spinner';
import { Switch } from './ui/switch';

interface Props {
  open: boolean;
  project: Project | null;
  profile: ProjectProfile | null;
  today: string;
  settings: Settings | null;
  queue: QueueSnapshot;
  onClose: () => void;
  onUpdated: (projectId: string, profile: ProjectProfile) => void;
  onProjectUpdated?: (project: Project) => void;
  onRequestConsentAndRefresh: (projectId: string) => void;
  onRunQueueItemNow: (itemId: string) => Promise<void>;
  onCancelQueueItem: (itemId: string) => Promise<void>;
  onToast: (msg: string) => void;
}

function statusMeta(status: string | undefined, needsConsent: boolean): { label: string; dot: string } {
  if (needsConsent && (status === 'pending' || !status)) {
    return { label: '待授权', dot: 'bg-signal' };
  }
  switch (status) {
    case 'ready':
      return { label: '已就绪', dot: 'bg-ink' };
    case 'profiling':
      return { label: '分析中', dot: 'bg-ink animate-pulse' };
    case 'failed':
      return { label: '分析失败', dot: 'bg-signal' };
    default:
      return { label: '待分析', dot: 'bg-zinc-300' };
  }
}

export function ProjectProfileModal({
  open,
  project,
  profile,
  today,
  settings,
  queue,
  onClose,
  onUpdated,
  onProjectUpdated,
  onRequestConsentAndRefresh,
  onRunQueueItemNow,
  onCancelQueueItem,
  onToast,
}: Props) {
  const [aliases, setAliases] = useState<string[]>([]);
  const [aliasDraft, setAliasDraft] = useState('');
  const [notes, setNotes] = useState('');
  const [knowledge, setKnowledge] = useState<string[]>([]);
  const [knowledgeDirty, setKnowledgeDirty] = useState(false);
  const [prMode, setPrMode] = useState(false);
  const [togglingPRMode, setTogglingPRMode] = useState(false);
  const [showAllModules, setShowAllModules] = useState(false);
  const [showAllKeywords, setShowAllKeywords] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open || !project) return;
    setAliases(profile?.aliases ?? []);
    setNotes(profile?.notes ?? '');
    setKnowledge(profile?.knowledge ?? []);
    setPrMode(Boolean(project.prMode));
    setKnowledgeDirty(false);
    setShowAllModules(false);
    setShowAllKeywords(false);
    setAliasDraft('');
    setError(null);
  }, [open, project?.id, project?.prMode, profile]);

  const handleTogglePRMode = async (enabled: boolean) => {
    if (!project || togglingPRMode) return;
    setTogglingPRMode(true);
    setPrMode(enabled);
    setError(null);
    try {
      const updated = await api.setProjectPRMode(project.id, enabled);
      onProjectUpdated?.(updated);
      onToast(enabled ? '已开启 PR 模式' : '已关闭 PR 模式');
    } catch (err) {
      setPrMode(Boolean(project.prMode));
      setError(parseBackendError(err).message);
    } finally {
      setTogglingPRMode(false);
    }
  };

  const addAlias = () => {
    const trimmed = aliasDraft.trim();
    if (!trimmed) return;
    if (aliases.some((a) => a.toLowerCase() === trimmed.toLowerCase())) {
      setAliasDraft('');
      return;
    }
    if (aliases.length >= 16) {
      setError('最多 16 个别名');
      return;
    }
    setAliases((prev) => [...prev, trimmed]);
    setAliasDraft('');
    setError(null);
  };

  const handleRefresh = async () => {
    if (!project) return;
    if (!settings?.consentGranted) {
      onRequestConsentAndRefresh(project.id);
      return;
    }
    setRefreshing(true);
    setError(null);
    try {
      const next = await api.refreshProjectProfile(project.id);
      onUpdated(project.id, next);
      if (queue.active && queue.active.id !== `profile:${project.id}`) {
        onToast(`已加入队列 · 当前正在处理 ${queue.active.title}`);
      } else {
        onToast('开始分析项目画像');
      }
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setRefreshing(false);
    }
  };

  const handleSave = async () => {
    if (!project) return;
    setSaving(true);
    setError(null);
    const pendingAlias = aliasDraft.trim();
    const finalAliases =
      pendingAlias && !aliases.some((a) => a.toLowerCase() === pendingAlias.toLowerCase())
        ? [...aliases, pendingAlias]
        : aliases;
    try {
      let next = await api.updateProjectHints(project.id, {
        aliases: finalAliases,
        notes: notes.trim(),
      });
      if (knowledgeDirty) {
        next = await api.updateProjectKnowledge(project.id, knowledge);
      }
      onUpdated(project.id, next);
      onToast('已保存');
      onClose();
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setSaving(false);
    }
  };

  const needsConsent = Boolean(settings && !settings.consentGranted);
  const st = statusMeta(profile?.status, needsConsent);
  const profileItemId = project ? `profile:${project.id}` : '';
  const activeProfileJob = queue.active?.id === profileItemId ? queue.active : null;
  const isProfilingNow = profile?.status === 'profiling' || Boolean(activeProfileJob);
  const queuedItem = queue.items.find((i) => i.id === profileItemId) ?? null;
  const now = useNow(open && isProfilingNow);
  const profileElapsedMs = activeProfileJob?.startedAt
    ? Math.max(0, now - new Date(activeProfileJob.startedAt).getTime())
    : 0;
  const busy = refreshing || isProfilingNow;
  const chip = 'rounded-md border border-hairline bg-zinc-50 px-1.5 text-meta text-zinc-600';
  const subTitle = 'mb-1.5 text-meta font-medium text-zinc-400';

  return (
    <Dialog open={open && Boolean(project)} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-[560px]">
        <DialogHeader>
          <div className="flex items-center gap-2.5">
            <DialogTitle>{project?.name}</DialogTitle>
            <span className="inline-flex items-center gap-1.5 text-meta text-zinc-500">
              <span className={`size-1.5 rounded-full ${st.dot}`} />
              <span key={st.label} className="inline-block animate-text-blur">
                {st.label}
              </span>
            </span>
          </div>
          {project?.path && (
            <p className="truncate font-mono text-meta text-zinc-400" title={project.path}>
              {project.path}
            </p>
          )}
        </DialogHeader>

        <DialogBody className="space-y-5">
          {project && (
            <div className="flex items-center justify-between gap-3 rounded-xl border border-hairline bg-canvas px-3.5 py-2.5">
              <div className="flex min-w-0 items-center gap-2.5">
                <GitPullRequest className="size-4 shrink-0 text-zinc-500" />
                <div className="min-w-0">
                  <div className="text-ui font-medium text-ink">PR 模式</div>
                  <div className="text-meta text-zinc-500">
                    要求外部 AI 通过 Skill 标记任务完成时必须登记 PR 编号并说明完成情况
                  </div>
                </div>
              </div>
              <Switch
                checked={prMode}
                disabled={togglingPRMode}
                onCheckedChange={(checked) => void handleTogglePRMode(checked)}
                aria-label="PR 模式"
              />
            </div>
          )}

          {needsConsent && profile?.status === 'pending' && project && (
            <div className="flex items-center gap-3 rounded-xl border border-hairline bg-canvas px-3.5 py-2.5">
              <span className="min-w-0 flex-1 text-ui text-zinc-700">需要数据授权后才会开始分析画像</span>
              <Button size="sm" variant="primary" onClick={() => onRequestConsentAndRefresh(project.id)}>
                授权并分析
              </Button>
            </div>
          )}

          {!needsConsent && queuedItem && queue.active && queue.active.id !== profileItemId && (
            <div className="flex items-center gap-3 rounded-xl border border-hairline bg-canvas px-3.5 py-2.5">
              <Spinner className="size-3.5 text-zinc-400" />
              <span className="min-w-0 flex-1 truncate text-ui text-zinc-600">
                {queuedItem.prioritized
                  ? `已置顶 · 等待「${queue.active.title}」完成`
                  : `排队中 · 当前正在执行「${queue.active.title}」`}
              </span>
              {!queuedItem.prioritized && (
                <Button size="xs" variant="secondary" onClick={() => void onRunQueueItemNow(profileItemId)}>
                  <Play className="size-2.5! fill-current" />
                  优先
                </Button>
              )}
            </div>
          )}

          {isProfilingNow && project && (
            <div className="rounded-xl border border-hairline bg-canvas px-3.5 py-2.5">
              <div className="flex items-center gap-2.5">
                <Spinner className="size-3.5 shrink-0 text-ink" />
                <span className="text-ui font-medium text-ink">
                  {activeProfileJob?.stage && activeProfileJob.stage !== 'profiling'
                    ? formatStageLabel(activeProfileJob.stage)
                    : '分析项目画像'}
                </span>
                {profileElapsedMs > 0 && (
                  <span className="text-meta tabular-nums text-zinc-400">
                    {formatElapsed(profileElapsedMs)}
                  </span>
                )}
                {(activeProfileJob?.stepCount || activeProfileJob?.filesRead) ? (
                  <span className="text-meta tabular-nums text-zinc-500">
                    · {activeProfileJob.stepCount ? `${activeProfileJob.stepCount} 步` : ''}
                    {activeProfileJob.stepCount && activeProfileJob.filesRead ? ' · ' : ''}
                    {activeProfileJob.filesRead ? `读 ${activeProfileJob.filesRead} 文件` : ''}
                  </span>
                ) : null}
                <Button
                  size="xs"
                  variant="ghost"
                  className="ml-auto"
                  onClick={() => void onCancelQueueItem(profileItemId)}
                >
                  <Square className="size-2.5! fill-current" />
                  停止
                </Button>
              </div>
              <p
                title={activeProfileJob?.detail || '正在只读分析项目结构与模块…'}
                className="mt-1.5 truncate pl-6 text-[12px] text-zinc-600"
              >
                {activeProfileJob?.detail || '正在只读分析项目结构与模块…'}
              </p>
            </div>
          )}

          {!needsConsent && !isProfilingNow && !queuedItem && profile?.stale && (
            <div className="flex items-center gap-3 rounded-xl border border-hairline bg-canvas px-3.5 py-2.5 animate-blur-in">
              <span className="size-1.5 shrink-0 rounded-full bg-zinc-500" />
              <span className="min-w-0 flex-1 text-ui text-zinc-600">代码仓库已有新提交，建议重新分析画像</span>
              <Button size="xs" variant="secondary" disabled={busy} onClick={() => void handleRefresh()}>
                重新分析
              </Button>
            </div>
          )}

          {profile?.error && (
            <div className="rounded-xl border border-hairline bg-canvas px-3.5 py-2.5 text-ui text-zinc-700">
              {profile.error.message}
            </div>
          )}

          {profile?.summary ? (
            <div>
              {profile.error && <div className={subTitle}>上次画像</div>}
              <p key={profile.summary} className="animate-text-blur text-body text-zinc-700">
                {profile.summary}
              </p>
            </div>
          ) : (
            <p className="text-body text-zinc-400">
              {isProfilingNow ? '分析中…' : '暂无画像'}
            </p>
          )}

          {((profile?.learningCount ?? 0) > 0 || (profile?.modules?.length ?? 0) > 0 || knowledge.length > 0) && (
            <div className="flex flex-wrap items-center gap-1.5 text-meta">
              {(profile?.learningCount ?? 0) > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full border border-emerald-200/80 bg-emerald-50 px-2.5 py-0.5 font-medium text-emerald-700">
                  <Sparkles className="size-3 shrink-0 text-emerald-600" />
                  已持续学习 <span className="tabular-nums">{profile!.learningCount}</span> 次
                </span>
              )}
              {(profile?.modules?.length ?? 0) > 0 && (
                <span className="inline-flex items-center rounded-full border border-hairline bg-subtle px-2.5 py-0.5 tabular-nums text-zinc-600">
                  {profile!.modules.length} 个模块
                </span>
              )}
              {(profile?.uiKeywords?.length ?? 0) > 0 && (
                <span className="inline-flex items-center rounded-full border border-hairline bg-subtle px-2.5 py-0.5 tabular-nums text-zinc-600">
                  {profile!.uiKeywords.length} 个界面词
                </span>
              )}
              {knowledge.length > 0 && (
                <span className="inline-flex items-center rounded-full border border-hairline bg-subtle px-2.5 py-0.5 tabular-nums text-zinc-600">
                  {knowledge.length} 条项目认知
                </span>
              )}
            </div>
          )}

          {(profile?.techStack?.length ?? 0) > 0 && (
            <div>
              <div className={subTitle}>技术栈</div>
              <div className="flex flex-wrap gap-1.5">
                {profile!.techStack.map((tech) => (
                  <span key={tech} className={`${chip} font-mono`}>
                    {tech}
                  </span>
                ))}
              </div>
            </div>
          )}

          {(profile?.modules?.length ?? 0) > 0 && (
            <div>
              <div className="mb-1.5 flex items-baseline justify-between gap-2">
                <span className="text-meta font-medium text-zinc-500">模块与页面映射</span>
                <span className="text-meta tabular-nums text-zinc-400">{profile!.modules.length} 项</span>
              </div>
              <div className="divide-y divide-zinc-100 rounded-xl border border-hairline bg-white">
                {(showAllModules ? profile!.modules : profile!.modules.slice(0, 6)).map((mod) => (
                  <div key={`${mod.name}-${mod.area}`} className="px-3.5 py-2">
                    <div className="flex items-baseline justify-between gap-3">
                      <span className="text-ui font-medium text-ink">{mod.name}</span>
                      <span className="truncate font-mono text-meta text-zinc-400">{mod.area}</span>
                    </div>
                    {mod.keywords?.length > 0 && (
                      <p className="mt-0.5 truncate text-meta text-zinc-500">
                        {mod.keywords.slice(0, 8).join(' · ')}
                      </p>
                    )}
                  </div>
                ))}
              </div>
              {profile!.modules.length > 6 && (
                <button
                  type="button"
                  onClick={() => setShowAllModules((v) => !v)}
                  className="mt-1.5 inline-flex items-center gap-0.5 text-meta font-medium text-zinc-500 transition-colors hover:text-ink"
                >
                  <span>{showAllModules ? '收起模块' : `展开全部 ${profile!.modules.length} 个模块`}</span>
                  <ChevronDown className={cn('size-3.5 transition-transform duration-200', showAllModules && 'rotate-180')} />
                </button>
              )}
            </div>
          )}

          {(profile?.uiKeywords?.length ?? 0) > 0 && (
            <div>
              <div className="mb-1.5 flex items-baseline justify-between gap-2">
                <span className="text-meta font-medium text-zinc-500">界面词与业务词</span>
                <span className="text-meta tabular-nums text-zinc-400">{profile!.uiKeywords.length} 项</span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {(showAllKeywords ? profile!.uiKeywords : profile!.uiKeywords.slice(0, 18)).map((kw) => (
                  <span key={kw} className={chip}>
                    {kw}
                  </span>
                ))}
              </div>
              {profile!.uiKeywords.length > 18 && (
                <button
                  type="button"
                  onClick={() => setShowAllKeywords((v) => !v)}
                  className="mt-1.5 inline-flex items-center gap-0.5 text-meta font-medium text-zinc-500 transition-colors hover:text-ink"
                >
                  <span>{showAllKeywords ? '收起' : `展开全部 ${profile!.uiKeywords.length} 个`}</span>
                  <ChevronDown className={cn('size-3.5 transition-transform duration-200', showAllKeywords && 'rotate-180')} />
                </button>
              )}
            </div>
          )}

          {knowledge.length > 0 && (
            <div>
              <div className="mb-1.5 flex items-baseline justify-between gap-2">
                <span className="text-meta font-medium text-zinc-500">已沉淀项目认知</span>
                <span className="text-meta text-zinc-400">随每次规划与澄清自动积累</span>
              </div>
              <ul className="divide-y divide-zinc-100 rounded-xl border border-hairline bg-white">
                {knowledge.map((fact, idx) => (
                  <li key={`${idx}-${fact}`} className="group/fact flex items-start gap-2 px-3.5 py-2 text-ui leading-[1.55] text-zinc-700">
                    <span className="min-w-0 flex-1 break-words">{fact}</span>
                    <button
                      type="button"
                      onClick={() => {
                        setKnowledge((prev) => prev.filter((_, i) => i !== idx));
                        setKnowledgeDirty(true);
                      }}
                      className="mt-0.5 shrink-0 rounded p-0.5 text-zinc-400 opacity-0 transition-opacity hover:bg-zinc-100 hover:text-ink group-hover/fact:opacity-100 focus-visible:opacity-100"
                      title="移除此条认知"
                      aria-label="移除此条认知"
                    >
                      <X className="size-3.5" />
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}

          <div>
            <div className={subTitle}>别名</div>
            <div className="flex gap-2">
              <Input
                value={aliasDraft}
                onChange={(e) => setAliasDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    addAlias();
                  }
                }}
                placeholder="回车添加"
                className="min-w-0 flex-1"
              />
              <Button size="lg" variant="secondary" onClick={addAlias}>
                添加
              </Button>
            </div>
            {aliases.length > 0 && (
              <div className="mt-2 flex flex-wrap gap-1.5">
                {aliases.map((alias) => (
                  <span key={alias} className={`${chip} inline-flex items-center gap-1`}>
                    <span>{alias}</span>
                    <button
                      type="button"
                      onClick={() => setAliases((prev) => prev.filter((a) => a !== alias))}
                      className="text-zinc-400 transition-colors hover:text-ink"
                      aria-label={`移除 ${alias}`}
                    >
                      <X className="size-3" />
                    </button>
                  </span>
                ))}
              </div>
            )}
          </div>

          <div>
            <div className="mb-1.5 flex items-baseline justify-between gap-2">
              <span className="text-meta font-medium text-zinc-400">备注与长期约定</span>
              <span className="text-meta text-zinc-400">
                {profile?.notesOrganizedDate
                  ? profile.notesOrganizedDate === today
                    ? '今日已自动整理'
                    : `已自动整理 · ${profile.notesOrganizedDate}`
                  : '每日排任务时自动归类整理'}
              </span>
            </div>
            <Textarea
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              rows={5}
              placeholder="可填写项目约定与归类提示；每日规划任务时会自动归类去重，你也可随时手动修改"
            />
          </div>

          {error && (
            <div className="rounded-xl border border-hairline bg-canvas px-3.5 py-2.5 text-ui text-zinc-700">
              {error}
            </div>
          )}
        </DialogBody>

        <DialogFooter>
          <Button variant="secondary" className="mr-auto" disabled={busy} onClick={() => void handleRefresh()}>
            {busy && <Spinner />}
            重新分析
          </Button>
          <Button variant="primary" disabled={saving} onClick={() => void handleSave()}>
            {saving && <Spinner />}
            保存
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

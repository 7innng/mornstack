import { useState, type ReactNode } from 'react';
import { Check, ChevronsUpDown, Pencil, Plus, ScanSearch, Trash2 } from 'lucide-react';
import { cn } from '../lib/utils';
import type { Project, ProjectProfile } from '../types';
import { BrandMark } from './BrandMark';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface Props {
  projects: Project[];
  profiles: Record<string, ProjectProfile>;
  runningProjectIds: ReadonlySet<string>;
  scopeId: string | null;
  needsConfirmCount: number;
  onScopeChange: (projectId: string | null) => void;
  onNewProject: () => void;
  onEditProject: (project: Project) => void;
  onOpenProfile: (project: Project) => void;
  onDeleteProject: (project: Project) => void;
}

function StatusDot({ running, status, stale }: { running: boolean; status?: string; stale?: boolean }) {
  if (running) return <span className="size-1.5 animate-breathe rounded-full bg-ink" title="规划中" />;
  if (status === 'profiling') return <span className="size-1.5 animate-breathe rounded-full bg-zinc-400" title="分析中" />;
  if (status === 'failed') return <span className="size-1.5 rounded-full bg-signal" title="分析失败" />;
  if (status === 'pending') return <span className="size-1.5 rounded-full bg-zinc-300" title="待分析" />;
  if (stale) return <span className="size-1.5 rounded-full bg-white ring-1 ring-inset ring-zinc-400" title="代码有新提交，建议刷新画像" />;
  return <span className="size-1.5" />;
}

/** Scope picker in the title bar: 全部项目 or one project, plus project management. */
export function ProjectSwitcher({
  projects,
  profiles,
  runningProjectIds,
  scopeId,
  needsConfirmCount,
  onScopeChange,
  onNewProject,
  onEditProject,
  onOpenProfile,
  onDeleteProject,
}: Props) {
  const [open, setOpen] = useState(false);
  const scoped = scopeId ? projects.find((p) => p.id === scopeId) : undefined;
  const close = () => setOpen(false);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className={cn(
          'inline-flex h-8 min-w-0 items-center gap-2 rounded-lg pl-2 pr-1.5 text-body font-medium text-ink outline-none',
          'transition-colors duration-150 hover:bg-zinc-950/[0.04] data-[state=open]:bg-zinc-950/[0.05]',
          'focus-visible:outline-2 focus-visible:outline-zinc-950/20',
        )}
      >
        {scoped ? (
          <StatusDot
            running={runningProjectIds.has(scoped.id)}
            status={profiles[scoped.id]?.status}
            stale={profiles[scoped.id]?.stale}
          />
        ) : (
          <BrandMark className="size-4" />
        )}
        <span key={scoped?.id ?? 'all'} className="max-w-[200px] truncate animate-text-blur">
          {scoped?.name ?? '全部项目'}
        </span>
        {!scoped && needsConfirmCount > 0 && <span className="size-1.5 rounded-full bg-signal" title="有待确认素材" />}
        <ChevronsUpDown className="size-3.5 text-zinc-400" />
      </PopoverTrigger>

      <PopoverContent align="start" sideOffset={8} className="w-[300px] p-1.5">
        <button
          type="button"
          onClick={() => {
            onScopeChange(null);
            close();
          }}
          className="flex h-9 w-full items-center gap-2.5 rounded-lg px-2 text-left text-ui text-zinc-800 outline-none transition-colors hover:bg-zinc-100 focus-visible:bg-zinc-100"
        >
          <BrandMark className="size-4 text-ink" />
          <span className="flex-1 font-medium text-ink">全部项目</span>
          {needsConfirmCount > 0 && (
            <span className="inline-flex items-center gap-1.5 text-meta tabular-nums text-zinc-500">
              <span className="size-1.5 rounded-full bg-signal" />
              {needsConfirmCount} 待确认
            </span>
          )}
          {!scopeId && <Check className="size-3.5 text-ink" />}
        </button>

        {projects.length > 0 && <div className="-mx-1.5 my-1.5 h-px bg-zinc-100" />}

        <ul className="max-h-[340px] overflow-y-auto">
          {projects.map((p) => {
            const selected = scopeId === p.id;
            return (
              <li key={p.id} className="group/row relative flex items-center rounded-lg transition-colors hover:bg-zinc-100">
                <button
                  type="button"
                  onClick={() => {
                    onScopeChange(p.id);
                    close();
                  }}
                  className="flex min-w-0 flex-1 items-center gap-2.5 rounded-lg py-1.5 pl-2 pr-24 text-left outline-none focus-visible:bg-zinc-100"
                >
                  <span className="flex w-4 justify-center">
                    <StatusDot
                      running={runningProjectIds.has(p.id)}
                      status={profiles[p.id]?.status}
                      stale={profiles[p.id]?.stale}
                    />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-ui font-medium text-ink">{p.name}</span>
                    <span className="block truncate font-mono text-meta text-zinc-400">{p.path}</span>
                  </span>
                </button>
                <span
                  className={cn(
                    'pointer-events-none absolute right-2 flex items-center transition-opacity duration-150',
                    selected ? 'opacity-100 group-hover/row:opacity-0' : 'opacity-0',
                  )}
                >
                  <Check className="size-3.5 text-ink" />
                </span>
                <span className="absolute right-1 flex items-center opacity-0 transition-opacity duration-150 group-hover/row:opacity-100 group-focus-within/row:opacity-100">
                  <RowAction label="画像" onClick={() => (close(), onOpenProfile(p))}>
                    <ScanSearch />
                  </RowAction>
                  <RowAction label="编辑" onClick={() => (close(), onEditProject(p))}>
                    <Pencil />
                  </RowAction>
                  <RowAction label="移除" onClick={() => (close(), onDeleteProject(p))}>
                    <Trash2 />
                  </RowAction>
                </span>
              </li>
            );
          })}
        </ul>

        <div className="-mx-1.5 my-1.5 h-px bg-zinc-100" />
        <button
          type="button"
          onClick={() => {
            close();
            onNewProject();
          }}
          className="flex h-9 w-full items-center gap-2.5 rounded-lg px-2 text-left text-ui text-zinc-600 outline-none transition-colors hover:bg-zinc-100 hover:text-ink focus-visible:bg-zinc-100"
        >
          <Plus className="size-4" />
          添加项目
        </button>
      </PopoverContent>
    </Popover>
  );
}

function RowAction({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      onClick={onClick}
      className="flex size-7 items-center justify-center rounded-md text-zinc-400 outline-none transition-colors hover:bg-white hover:text-ink focus-visible:bg-white focus-visible:text-ink [&_svg]:size-3.5"
    >
      {children}
    </button>
  );
}

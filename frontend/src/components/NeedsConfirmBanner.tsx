import { useRef, useState } from 'react';
import { ChevronDown, Image as ImageIcon } from 'lucide-react';
import { dayTitle } from '../lib/dates';
import { cn } from '../lib/utils';
import type { DateContext, Project, TodoItem } from '../types';
import { Button } from './ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from './ui/collapsible';

interface Props {
  items: TodoItem[];
  projects: Project[];
  dates: DateContext;
  onAssign: (todoId: string, projectId: string) => Promise<boolean>;
  onNewProject: () => void;
}

/** Materials from other days that the router could not place confidently. */
export function NeedsConfirmBanner({ items, projects, dates, onAssign, onNewProject }: Props) {
  const [open, setOpen] = useState(false);
  // Keep the last non-empty list so the bar can animate out with its content.
  const lastItems = useRef(items);
  if (items.length > 0) lastItems.current = items;
  const shown = items.length > 0 ? items : lastItems.current;
  const visible = items.length > 0;
  // The inbox lists its own day inline, so name where these come from.
  const label = shown.every((t) => t.targetDate === dates.today)
    ? '今日待选项目'
    : shown.every((t) => t.targetDate === dates.tomorrow)
      ? '明日待选项目'
      : '其他日期待选项目';

  return (
    <div
      aria-hidden={!visible}
      className={cn(
        'grid shrink-0 transition-[grid-template-rows,opacity] duration-300 ease-out-quint',
        visible ? 'grid-rows-[1fr] opacity-100' : 'grid-rows-[0fr] opacity-0',
      )}
    >
      <div className="min-h-0 overflow-hidden">
        <Collapsible open={open} onOpenChange={setOpen} className="border-t border-amber-200/70 bg-amber-50/40">
          <CollapsibleTrigger className="group/nc flex h-10 w-full items-center gap-2 px-5 text-left text-ui outline-none transition-colors hover:bg-amber-50/80">
            <span className="size-1.5 rounded-full bg-amber-500" />
            <span key={label} className="inline-block animate-text-blur font-medium text-amber-900">
              {label}
            </span>
            <span className="tabular-nums text-amber-700/75">{shown.length}</span>
            <ChevronDown className="ml-auto size-3.5 text-amber-700/70 transition-transform duration-300 ease-out-quint group-data-[state=open]/nc:rotate-180" />
          </CollapsibleTrigger>
          <CollapsibleContent>
            <ul className="max-h-[280px] space-y-2 overflow-y-auto px-4 pb-3.5 pt-0.5">
              {shown.map((t) => (
                <li
                  key={t.id}
                  className="rounded-lg border border-hairline bg-white px-3.5 py-2.5"
                >
                  <div className="flex items-center gap-2 text-meta text-zinc-400">
                    <span>{dayTitle(t.targetDate, dates)}</span>
                    {t.images.length > 0 && (
                      <span className="inline-flex items-center gap-1">
                        <ImageIcon className="size-3" />
                        <span className="tabular-nums">{t.images.length}</span>
                      </span>
                    )}
                  </div>
                  <p className="mt-0.5 line-clamp-2 text-ui text-zinc-700">{t.text || '截图'}</p>
                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    {projects.length > 0 && <span className="mr-0.5 text-meta text-zinc-400">归入</span>}
                    {projects.length === 0 ? (
                      <Button size="xs" variant="primary" onClick={onNewProject}>
                        添加项目
                      </Button>
                    ) : (
                      orderedProjects(t, projects).map((p) => (
                        <Button key={p.id} size="xs" variant="secondary" onClick={() => void onAssign(t.id, p.id)}>
                          {p.name}
                        </Button>
                      ))
                    )}
                  </div>
                </li>
              ))}
            </ul>
          </CollapsibleContent>
        </Collapsible>
      </div>
    </div>
  );
}

/** Router candidates first (by confidence), then the remaining projects. */
function orderedProjects(todo: TodoItem, projects: Project[]): Project[] {
  const rank = new Map((todo.routeCandidates ?? []).map((c) => [c.projectId, c.confidence]));
  return [...projects].sort((a, b) => (rank.get(b.id) ?? -1) - (rank.get(a.id) ?? -1)).slice(0, 4);
}

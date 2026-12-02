import { useEffect, useState, type FormEvent } from 'react';
import { FolderOpen } from 'lucide-react';
import { api } from '../lib/api';
import { parseBackendError } from '../lib/errors';
import type { Project } from '../types';
import { Button } from './ui/button';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogDescription } from './ui/dialog';
import { Input, Label } from './ui/input';
import { Spinner } from './ui/spinner';
import { Switch } from './ui/switch';

interface Props {
  open: boolean;
  editing: Project | null;
  onClose: () => void;
  onSaved: (project: Project) => void;
}

export function ProjectModal({ open, editing, onClose, onSaved }: Props) {
  const [name, setName] = useState('');
  const [path, setPath] = useState('');
  const [prMode, setPrMode] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setName(editing?.name ?? '');
    setPath(editing?.path ?? '');
    setPrMode(Boolean(editing?.prMode));
    setError(null);
  }, [open, editing]);

  const browse = async () => {
    try {
      const selected = await api.pickProjectDirectory();
      if (selected) {
        setPath(selected);
        if (!name.trim()) {
          const base = selected.split('/').filter(Boolean).pop();
          if (base) setName(base);
        }
        setError(null);
      }
    } catch (err) {
      setError(parseBackendError(err).message);
    }
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !path.trim()) {
      setError('请选择目录并填写名称');
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const saved = editing
        ? await api.updateProject(editing.id, { name: name.trim(), path: path.trim(), prMode })
        : await api.createProject({ name: name.trim(), path: path.trim(), prMode });
      onSaved(saved);
      onClose();
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-[440px]">
        <DialogHeader>
          <DialogTitle>{editing ? '编辑项目' : '添加项目'}</DialogTitle>
          {!editing && <DialogDescription>添加后会自动分析项目画像，用于归类与规划。</DialogDescription>}
        </DialogHeader>

        <form onSubmit={(e) => void submit(e)} className="flex min-h-0 flex-1 flex-col">
          <DialogBody className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="project-path">目录</Label>
              <div className="flex gap-2">
                <Input
                  id="project-path"
                  value={path}
                  onChange={(e) => setPath(e.target.value)}
                  placeholder="/Users/me/Code/project"
                  spellCheck={false}
                  className="min-w-0 flex-1 font-mono text-ui"
                />
                <Button size="lg" onClick={() => void browse()}>
                  <FolderOpen />
                  选择
                </Button>
              </div>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="project-name">名称</Label>
              <Input
                id="project-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="项目名称"
              />
            </div>

            <div className="flex items-center justify-between gap-3 rounded-xl border border-hairline bg-canvas px-3.5 py-2.5">
              <div className="min-w-0">
                <div className="text-ui font-medium text-ink">PR 模式</div>
                <div className="text-meta text-zinc-500">
                  开启后，外部 AI 通过 Skill 标记任务完成时必须登记 PR 编号并说明完成情况
                </div>
              </div>
              <Switch checked={prMode} onCheckedChange={setPrMode} aria-label="PR 模式" />
            </div>

            {error && (
              <p className="rounded-lg border border-hairline bg-canvas px-3 py-2 text-ui text-zinc-700 animate-blur-in">
                {error}
              </p>
            )}
          </DialogBody>

          <DialogFooter>
            <Button onClick={onClose}>取消</Button>
            <Button type="submit" variant="primary" disabled={saving}>
              {saving && <Spinner />}
              {editing ? '保存' : '添加'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

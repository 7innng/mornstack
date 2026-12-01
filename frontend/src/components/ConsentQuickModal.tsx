import { useState } from 'react';
import { ShieldCheck } from 'lucide-react';
import type { Settings } from '../types';
import { Button } from './ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog';
import { Spinner } from './ui/spinner';

interface Props {
  open: boolean;
  settings: Settings | null;
  actionLabel?: string;
  onClose: () => void;
  onConfirm: () => Promise<void>;
}

export function ConsentQuickModal({ open, settings, actionLabel = '同意并继续', onClose, onConfirm }: Props) {
  const [submitting, setSubmitting] = useState(false);
  const target = (settings?.connectionMode === 'custom' || settings?.connectionMode === 'api') ? settings.baseUrl : settings?.connectionMode === 'magpie' ? '本机 Magpie' : 'Codex';

  return (
    <Dialog open={open && Boolean(settings)} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-[420px]">
        <DialogHeader className="pt-6">
          <span className="mb-3 flex size-9 items-center justify-center rounded-xl border border-hairline bg-canvas text-ink">
            <ShieldCheck className="size-[18px]" />
          </span>
          <DialogTitle>数据授权</DialogTitle>
          <DialogDescription className="text-body text-zinc-500">
            启用 AI 后，素材、截图及任务所需的代码片段会发送至 {target}。
          </DialogDescription>
        </DialogHeader>
        <DialogFooter className="mt-2">
          <Button onClick={onClose}>取消</Button>
          <Button
            variant="primary"
            disabled={submitting}
            onClick={async () => {
              setSubmitting(true);
              try {
                await onConfirm();
              } finally {
                setSubmitting(false);
              }
            }}
          >
            {submitting && <Spinner />}
            {actionLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

import { X } from 'lucide-react';
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle } from './ui/dialog';

interface Props {
  open: boolean;
  src: string | null;
  caption?: string;
  onClose: () => void;
}

/** Full-size screenshot viewer; keeps the image while animating closed. */
export function ImageLightbox({ open, src, caption, onClose }: Props) {
  return (
    <Dialog open={open && Boolean(src)} onOpenChange={(next) => !next && onClose()}>
      <DialogContent
        hideCloseButton
        overlayClassName="bg-zinc-950/70"
        className="max-h-none w-auto max-w-[92vw] items-center gap-3 border-0 bg-transparent p-0 shadow-none"
      >
        <DialogTitle className="sr-only">截图预览</DialogTitle>
        <DialogDescription className="sr-only">{caption || '截图预览'}</DialogDescription>
        {src && (
          <>
            <div className="relative">
              <img
                src={src}
                alt={caption || '截图'}
                className="max-h-[82vh] max-w-[88vw] rounded-xl bg-zinc-950 object-contain shadow-float ring-1 ring-white/10"
              />
              <DialogClose
                className="absolute -right-3 -top-3 flex size-8 items-center justify-center rounded-full bg-white text-ink shadow-pop outline-none transition-transform duration-150 hover:scale-105 active:scale-95"
                aria-label="关闭"
              >
                <X className="size-4" />
              </DialogClose>
            </div>
            {caption && (
              <p className="rounded-full bg-zinc-950/70 px-3 py-1 text-meta tabular-nums text-zinc-200">{caption}</p>
            )}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

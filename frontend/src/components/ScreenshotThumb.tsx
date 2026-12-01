import { memo, useEffect, useState } from 'react';
import { ImageOff } from 'lucide-react';
import { loadFullImageDataUrl, loadThumbnailUrl } from '../lib/images';
import { cn } from '../lib/utils';
import type { ImageMeta } from '../types';

interface Props {
  image: ImageMeta;
  size?: 'sm' | 'md';
  onClick?: (dataUrl: string) => void;
  className?: string;
}

export const ScreenshotThumb = memo(function ScreenshotThumb({ image, size = 'md', onClick, className }: Props) {
  const [src, setSrc] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let alive = true;
    setFailed(false);
    setLoaded(false);
    loadThumbnailUrl(image.id)
      .then((url) => {
        if (alive) setSrc(url);
      })
      .catch(() => {
        if (alive) setFailed(true);
      });
    return () => {
      alive = false;
    };
  }, [image.id]);

  const dims = size === 'sm' ? 'size-10 rounded-md' : 'size-14 rounded-lg';

  if (failed) {
    return (
      <div
        className={cn(dims, 'flex items-center justify-center border border-hairline bg-zinc-50 text-zinc-300', className)}
        title="无法加载"
      >
        <ImageOff className="size-4" />
      </div>
    );
  }

  const openFull = async () => {
    if (!onClick || !src) return;
    try {
      onClick(await loadFullImageDataUrl(image.id));
    } catch {
      onClick(src);
    }
  };

  return (
    <button
      type="button"
      onClick={() => void openFull()}
      className={cn(
        dims,
        'relative shrink-0 overflow-hidden border border-hairline bg-zinc-100 outline-none',
        'transition-[border-color,transform,box-shadow] duration-150 ease-out hover:border-zinc-400 active:scale-[0.97]',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-950/25',
        className,
      )}
      title="查看大图"
    >
      {src && (
        <img
          src={src}
          alt="截图"
          decoding="async"
          onLoad={() => setLoaded(true)}
          className={cn(
            'h-full w-full object-cover transition-opacity duration-300',
            loaded ? 'opacity-100' : 'opacity-0',
          )}
        />
      )}
    </button>
  );
});

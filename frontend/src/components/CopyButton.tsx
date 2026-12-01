import { Check, Copy } from 'lucide-react';
import { copyText } from '../lib/clipboard';
import { useTimedFlag } from '../lib/hooks';
import { cn } from '../lib/utils';
import { Button, type ButtonSize, type ButtonVariant } from './ui/button';

interface Props {
  text: string;
  variant?: ButtonVariant;
  size?: ButtonSize;
  label?: string;
  className?: string;
  onError?: (message: string) => void;
}

/** Copy with an icon crossfade and a short "已复制" confirmation. */
export function CopyButton({ text, variant = 'secondary', size = 'sm', label = '复制', className, onError }: Props) {
  const [copied, flash] = useTimedFlag(1600);
  const iconOnly = size === 'icon' || size === 'icon-sm' || size === 'icon-xs';

  return (
    <Button
      variant={variant}
      size={size}
      title={iconOnly ? label : undefined}
      aria-label={label}
      className={cn(!iconOnly && 'min-w-[72px]', className)}
      onClick={async (e) => {
        e.stopPropagation();
        try {
          await copyText(text);
          flash();
        } catch {
          onError?.('复制失败');
        }
      }}
    >
      <span className="relative size-3.5">
        <Copy
          className={cn(
            'absolute inset-0 transition-[opacity,transform] duration-200 ease-out',
            copied ? 'scale-50 opacity-0' : 'scale-100 opacity-100',
          )}
        />
        <Check
          className={cn(
            'absolute inset-0 transition-[opacity,transform] duration-200 ease-out',
            copied ? 'scale-100 opacity-100' : 'scale-50 opacity-0',
          )}
        />
      </span>
      {!iconOnly && (
        <span key={copied ? 'copied' : 'idle'} className="inline-block animate-text-blur">
          {copied ? '已复制' : label}
        </span>
      )}
    </Button>
  );
}

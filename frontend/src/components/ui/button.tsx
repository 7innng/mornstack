import * as React from 'react';
import { cn } from '../../lib/utils';

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'subtle' | 'danger' | 'link';
export type ButtonSize = 'xs' | 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm' | 'icon-xs';

const base =
  'inline-flex shrink-0 select-none items-center justify-center whitespace-nowrap font-medium outline-none ' +
  'transition-[background-color,border-color,color,box-shadow,opacity,transform] duration-150 ease-out ' +
  'active:scale-[0.97] disabled:pointer-events-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-950/25 ' +
  '[&_svg]:pointer-events-none [&_svg]:size-3.5 [&_svg]:shrink-0';

const variants: Record<ButtonVariant, string> = {
  primary:
    'bg-ink text-white shadow-[0_1px_2px_rgb(9_9_11/0.14),inset_0_1px_0_rgb(255_255_255/0.08)] hover:bg-zinc-800 ' +
    'disabled:bg-zinc-100 disabled:text-zinc-400 disabled:shadow-none',
  secondary:
    'border border-hairline bg-white text-zinc-800 shadow-card hover:border-zinc-300 hover:bg-zinc-50 hover:text-ink ' +
    'disabled:text-zinc-400 disabled:shadow-none',
  ghost: 'text-zinc-600 hover:bg-zinc-950/[0.05] hover:text-ink disabled:text-zinc-300',
  subtle: 'bg-zinc-100 text-zinc-800 hover:bg-zinc-200/70 hover:text-ink disabled:text-zinc-400',
  danger: 'bg-red-600 text-white shadow-card hover:bg-red-700 disabled:opacity-50',
  link: 'h-auto px-0 text-zinc-500 underline-offset-4 hover:text-ink hover:underline active:scale-100',
};

const sizes: Record<ButtonSize, string> = {
  xs: 'h-6 gap-1 rounded-md px-2 text-ui',
  sm: 'h-7 gap-1.5 rounded-md px-2.5 text-ui',
  md: 'h-8 gap-1.5 rounded-lg px-3 text-ui',
  lg: 'h-9 gap-2 rounded-lg px-4 text-ui',
  icon: 'size-8 rounded-lg',
  'icon-sm': 'size-7 rounded-md',
  'icon-xs': 'size-6 rounded-md',
};

export function buttonVariants({
  variant = 'secondary',
  size = 'md',
  className,
}: { variant?: ButtonVariant; size?: ButtonSize; className?: string } = {}) {
  return cn(base, variants[variant], variant === 'link' ? '' : sizes[size], className);
}

export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant = 'secondary', size = 'md', type = 'button', ...props }, ref) => (
    <button ref={ref} type={type} className={buttonVariants({ variant, size, className })} {...props} />
  ),
);
Button.displayName = 'Button';

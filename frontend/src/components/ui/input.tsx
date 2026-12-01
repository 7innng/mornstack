import * as React from 'react';
import { cn } from '../../lib/utils';

const field =
  'w-full rounded-lg border border-hairline bg-white text-body text-ink shadow-card outline-none ' +
  'placeholder:text-zinc-400 transition-[border-color,box-shadow] duration-150 ' +
  'hover:border-zinc-300 focus:border-zinc-400 focus:shadow-[0_0_0_4px_rgb(9_9_11/0.05)] ' +
  'disabled:cursor-not-allowed disabled:opacity-50';

export const Input = React.forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>(
  ({ className, type = 'text', ...props }, ref) => (
    <input ref={ref} type={type} className={cn(field, 'h-9 px-3', className)} {...props} />
  ),
);
Input.displayName = 'Input';

export const Textarea = React.forwardRef<
  HTMLTextAreaElement,
  React.TextareaHTMLAttributes<HTMLTextAreaElement>
>(({ className, ...props }, ref) => (
  <textarea ref={ref} className={cn(field, 'resize-none px-3 py-2 leading-[1.6]', className)} {...props} />
));
Textarea.displayName = 'Textarea';

export function Label({ className, ...props }: React.LabelHTMLAttributes<HTMLLabelElement>) {
  return <label className={cn('text-ui font-medium text-zinc-800', className)} {...props} />;
}

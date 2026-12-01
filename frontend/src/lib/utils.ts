import { clsx, type ClassValue } from 'clsx';
import { extendTailwindMerge } from 'tailwind-merge';

/**
 * tailwind-merge must know the custom @theme tokens from index.css; otherwise it
 * reads `text-ui` / `text-meta` as colors and silently drops `text-white` or the
 * font size, and treats `shadow-card` as a shadow color.
 */
const twMerge = extendTailwindMerge({
  extend: {
    theme: {
      text: ['title', 'task', 'body', 'ui', 'meta'],
      shadow: ['card', 'pop', 'float'],
      ease: ['out-quint', 'spring'],
      animate: ['rise', 'shimmer', 'breathe', 'draw', 'shake', 'rail'],
    },
  },
});

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

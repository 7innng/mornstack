import { ClipboardSetText } from '../../wailsjs/runtime/runtime';

export async function copyText(text: string): Promise<void> {
  try {
    const ok = await ClipboardSetText(text);
    if (ok) return;
  } catch {
    // Fall through to the browser clipboard API when running outside Wails.
  }
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const textarea = document.createElement('textarea');
  textarea.value = text;
  textarea.style.position = 'fixed';
  textarea.style.opacity = '0';
  document.body.appendChild(textarea);
  textarea.select();
  document.execCommand('copy');
  document.body.removeChild(textarea);
}

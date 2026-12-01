import { api } from './api';
import type { PendingImageDraft } from '../types';

const ALLOWED_MIMES = new Set(['image/png', 'image/jpeg', 'image/gif']);
const MAX_IMAGE_BYTES = 10 * 1024 * 1024;
const THUMB_MAX_PX = 160;
const MAX_CACHED_THUMBS = 48;

// Keep only tiny downscaled Blob URLs in memory for thumbnails (cuts WKWebView
// GPU texture memory by >95% and eliminates scroll jank).
const thumbCache = new Map<string, string>();
const thumbInflight = new Map<string, Promise<string>>();

function downscaleDataUrlToThumbBlob(dataUrl: string): Promise<string> {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      const w = img.naturalWidth || img.width;
      const h = img.naturalHeight || img.height;
      if (!w || !h) {
        resolve(dataUrl);
        return;
      }
      const scale = Math.min(1, THUMB_MAX_PX / Math.max(w, h));
      const tw = Math.max(1, Math.round(w * scale));
      const th = Math.max(1, Math.round(h * scale));
      const canvas = document.createElement('canvas');
      canvas.width = tw;
      canvas.height = th;
      const ctx = canvas.getContext('2d');
      if (!ctx) {
        resolve(dataUrl);
        return;
      }
      ctx.imageSmoothingEnabled = true;
      ctx.imageSmoothingQuality = 'medium';
      ctx.drawImage(img, 0, 0, tw, th);
      canvas.toBlob(
        (blob) => {
          if (!blob) {
            resolve(dataUrl);
            return;
          }
          resolve(URL.createObjectURL(blob));
        },
        'image/jpeg',
        0.82,
      );
    };
    img.onerror = () => resolve(dataUrl);
    img.src = dataUrl;
  });
}

export async function loadThumbnailUrl(imageId: string): Promise<string> {
  const cached = thumbCache.get(imageId);
  if (cached) return cached;

  const pending = thumbInflight.get(imageId);
  if (pending) return pending;

  const promise = api
    .getImage(imageId)
    .then(async (data) => {
      const fullDataUrl = `data:${data.mimeType};base64,${data.base64}`;
      const thumbUrl = await downscaleDataUrlToThumbBlob(fullDataUrl);
      if (thumbCache.size >= MAX_CACHED_THUMBS) {
        const oldestKey = thumbCache.keys().next().value;
        if (oldestKey) {
          const oldUrl = thumbCache.get(oldestKey);
          thumbCache.delete(oldestKey);
          if (oldUrl && oldUrl.startsWith('blob:')) {
            URL.revokeObjectURL(oldUrl);
          }
        }
      }
      thumbCache.set(imageId, thumbUrl);
      return thumbUrl;
    })
    .finally(() => {
      thumbInflight.delete(imageId);
    });

  thumbInflight.set(imageId, promise);
  return promise;
}

// On-demand full-resolution loader strictly for Lightbox preview (not cached
// long-term so idle RAM stays low).
export async function loadFullImageDataUrl(imageId: string): Promise<string> {
  const data = await api.getImage(imageId);
  return `data:${data.mimeType};base64,${data.base64}`;
}

export function clearThumbnailCache(): void {
  for (const url of thumbCache.values()) {
    if (url.startsWith('blob:')) URL.revokeObjectURL(url);
  }
  thumbCache.clear();
}

export function revokeDraftUrl(draft: Pick<PendingImageDraft, 'previewUrl'>): void {
  if (draft.previewUrl.startsWith('blob:')) {
    URL.revokeObjectURL(draft.previewUrl);
  }
}

export function revokeDraftUrls(drafts: readonly Pick<PendingImageDraft, 'previewUrl'>[]): void {
  for (const d of drafts) revokeDraftUrl(d);
}

export function readFileAsDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(new Error('无法读取图片文件'));
    reader.readAsDataURL(file);
  });
}

function convertImageToPngDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const objectUrl = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      try {
        const canvas = document.createElement('canvas');
        canvas.width = img.naturalWidth || img.width;
        canvas.height = img.naturalHeight || img.height;
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          reject(new Error('无法转换剪贴板图片格式'));
          return;
        }
        ctx.drawImage(img, 0, 0);
        resolve(canvas.toDataURL('image/png'));
      } finally {
        URL.revokeObjectURL(objectUrl);
      }
    };
    img.onerror = () => {
      URL.revokeObjectURL(objectUrl);
      reject(new Error('不支持该图片格式，请使用 PNG / JPEG / GIF'));
    };
    img.src = objectUrl;
  });
}

export async function filesToPendingDrafts(
  files: Iterable<File>,
): Promise<{ drafts: PendingImageDraft[]; warnings: string[] }> {
  const drafts: PendingImageDraft[] = [];
  const warnings: string[] = [];

  for (const file of files) {
    if (!file.type.startsWith('image/')) continue;
    if (file.size > MAX_IMAGE_BYTES) {
      warnings.push(`图片「${file.name || '剪贴板截图'}」超过 10MB 限制，已跳过。`);
      continue;
    }
    try {
      const dataUrl = ALLOWED_MIMES.has(file.type)
        ? await readFileAsDataUrl(file)
        : await convertImageToPngDataUrl(file);
      const thumbUrl = await downscaleDataUrlToThumbBlob(dataUrl);
      drafts.push({
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        previewUrl: thumbUrl,
        name: file.name || '剪贴板截图.png',
        input: { base64: dataUrl },
      });
    } catch (err) {
      warnings.push(err instanceof Error ? err.message : '读取图片失败');
    }
  }

  return { drafts, warnings };
}

export function extractClipboardImageFiles(clipboardData: DataTransfer | null): File[] {
  if (!clipboardData) return [];
  const files: File[] = [];
  if (clipboardData.items) {
    for (const item of Array.from(clipboardData.items)) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const file = item.getAsFile();
        if (file) files.push(file);
      }
    }
  }
  if (files.length === 0 && clipboardData.files) {
    for (const file of Array.from(clipboardData.files)) {
      if (file.type.startsWith('image/')) files.push(file);
    }
  }
  return files;
}

import type { BackendError, ErrorCode } from '../types';

const KNOWN_CODES: ReadonlySet<string> = new Set([
  'invalid_input',
  'not_found',
  'conflict',
  'consent_required',
  'no_todos',
  'codex_not_found',
  'sandbox_unsupported',
  'login_required',
  'gateway_unavailable',
  'model_unavailable',
  'rate_limited',
  'run_failed',
  'invalid_plan',
  'input_too_large',
  'timed_out',
  'canceled',
  'superseded',
  'interrupted',
  'internal',
]);

export function parseBackendError(err: unknown): BackendError {
  if (!err) {
    return { code: 'internal', message: '操作未能完成。' };
  }
  if (typeof err === 'object' && err !== null && 'code' in err && 'message' in err) {
    const record = err as { code?: unknown; message?: unknown };
    return {
      code: String(record.code ?? 'internal') as ErrorCode,
      message: String(record.message ?? '操作未能完成。'),
    };
  }
  const raw = err instanceof Error ? err.message : String(err);
  const colonIdx = raw.indexOf(':');
  if (colonIdx > 0) {
    const candidate = raw.slice(0, colonIdx).trim();
    if (KNOWN_CODES.has(candidate)) {
      return {
        code: candidate as ErrorCode,
        message: raw.slice(colonIdx + 1).trim(),
      };
    }
  }
  return { code: 'internal', message: raw };
}

export type ErrorAction = 'settings' | 'login' | 'consent';

export function formatErrorFriendly(err: BackendError): { title: string; detail: string; action?: ErrorAction } {
  switch (err.code) {
    case 'consent_required':
      return { title: '需要授权', detail: '规划前请确认发送的数据范围。', action: 'consent' };
    case 'login_required':
      return { title: '未登录 Codex', detail: '请在设置中登录后重试。', action: 'login' };
    case 'codex_not_found':
      return { title: '未找到 Codex', detail: '请先安装 Codex，或在设置中指定路径。', action: 'settings' };
    case 'sandbox_unsupported':
      return { title: '无法建立只读保护', detail: err.message, action: 'settings' };
    case 'gateway_unavailable':
      return { title: '无法连接 Magpie', detail: '请确认 Magpie 正在运行，或改用直连。', action: 'settings' };
    case 'model_unavailable':
      return { title: '模型不可用', detail: '请在设置中更换模型。', action: 'settings' };
    case 'rate_limited':
      return { title: '请求受限', detail: '请稍后重试，上一版计划已保留。' };
    case 'no_todos':
      return { title: '暂无素材', detail: '先收集素材，再生成计划。' };
    case 'timed_out':
      return { title: '规划超时', detail: '上一版计划已保留，可稍后重试。' };
    case 'canceled':
      return { title: '已取消', detail: '上一版计划已保留。' };
    case 'superseded':
      return { title: '素材已更新', detail: '旧的规划已自动作废。' };
    case 'conflict':
      return { title: '规划队列已满', detail: '请等当前规划完成后再试。' };
    case 'input_too_large':
      return { title: '素材过多', detail: '请精简素材后重试。' };
    default:
      return { title: '规划失败', detail: err.message };
  }
}

export function formatStageLabel(stage: string): string {
  switch (stage) {
    case 'queued':
      return '排队中';
    case 'checkingRuntime':
      return '检查环境';
    case 'starting':
      return '准备中';
    case 'readingProject':
      return '阅读代码';
    case 'thinking':
      return '深度推理';
    case 'planning':
      return '分析需求';
    case 'generating':
      return '生成计划';
    case 'validating':
      return '校验结果';
    case 'profiling':
      return '分析画像';
    default:
      return '规划中';
  }
}

export function formatDuration(ms: number): string {
  if (!ms || ms < 1000) return '< 1s';
  const sec = Math.floor(ms / 1000);
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  const rem = sec % 60;
  return `${min}m ${rem}s`;
}

export function formatTokens(n: number): string {
  if (!n) return '0';
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

/** Translates built-in English router diagnostics into concise Chinese while preserving model-written reasons. */
export function formatRouteReason(reason: string | undefined): string {
  if (!reason) return '';
  const trimmed = reason.trim();
  const map: Record<string, string> = {
    'Add a project, then assign this capture.': '请先添加项目，再归属此素材',
    'This is the only project.': '当前仅有一个项目，已自动归入',
    'Automatic routing is off or not authorized. Choose a project.': '自动归类未开启或尚未授权，请手动选择项目',
    'Automatic routing is unavailable. Choose a project.': '暂无法自动归类，请手动选择项目',
    'Automatic routing is unavailable for this project list. Choose a project.': '项目数量超出自动归类范围，请手动选择',
    'Automatic routing did not finish. Choose a project or retry.': '自动归类超时未完成，请手动选择或重试',
    'Could not read the project list. Choose a project.': '读取项目列表失败，请手动选择项目',
    'A screenshot is unavailable. Choose a project.': '部分截图不可用，请手动选择项目',
    'Could not evaluate the capture automatically. Choose a project or retry.': '自动识别失败，请手动选择或重试',
    'Could not verify the routing result. Choose a project or retry.': '自动识别结果未通过校验，请手动选择或重试',
    'The suggested project is no longer available. Choose a project.': '建议的项目已不存在，请重新选择',
  };
  return map[trimmed] ?? trimmed;
}

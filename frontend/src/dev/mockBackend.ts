/**
 * Dev-only stand-in for the Wails Go bindings, so the UI can be previewed in a
 * plain browser (`npm run dev`). Loaded from main.tsx only when
 * `import.meta.env.DEV` and no real `window.go` bridge exists; never bundled
 * into production builds.
 */
import { localDateContext } from '../lib/dates';
import type {
  Batch,
  ImageMeta,
  PlanRun,
  PlanTask,
  Project,
  ProjectProfile,
  Settings,
  TodoItem,
} from '../types';

type Listener = { cb: (payload: unknown) => void; remaining: number };
const listeners = new Map<string, Set<Listener>>();

function emit(name: string, payload: unknown) {
  const set = listeners.get(name);
  if (!set) return;
  for (const l of [...set]) {
    l.cb(structuredClone(payload));
    if (l.remaining > 0 && --l.remaining === 0) set.delete(l);
  }
}

const later = <T,>(value: T, ms = 90): Promise<T> =>
  new Promise((resolve) => window.setTimeout(() => resolve(structuredClone(value)), ms));
const fail = (code: string, message: string) => Promise.reject({ code, message });

let seq = 100;
const uid = (prefix: string) => `${prefix}-${(seq++).toString(36)}`;

// ─── Fake chat screenshots ───

const imageCache = new Map<string, string>();

function drawChat(seed: number): string {
  const w = 360;
  const h = 560;
  const canvas = document.createElement('canvas');
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext('2d');
  if (!ctx) return '';
  let state = seed * 7919 + 17;
  const rand = () => {
    state = (state * 9301 + 49297) % 233280;
    return state / 233280;
  };
  const rr = (x: number, y: number, bw: number, bh: number, r: number) => {
    ctx.beginPath();
    ctx.moveTo(x + r, y);
    ctx.arcTo(x + bw, y, x + bw, y + bh, r);
    ctx.arcTo(x + bw, y + bh, x, y + bh, r);
    ctx.arcTo(x, y + bh, x, y, r);
    ctx.arcTo(x, y, x + bw, y, r);
    ctx.closePath();
    ctx.fill();
  };
  ctx.fillStyle = ['#EDEDED', '#F2F0EB', '#E8EDF3'][seed % 3];
  ctx.fillRect(0, 0, w, h);
  ctx.fillStyle = 'rgba(0,0,0,0.045)';
  ctx.fillRect(0, 0, w, 52);
  ctx.fillStyle = '#18181B';
  ctx.font = '600 15px -apple-system, "PingFang SC", sans-serif';
  ctx.fillText(['产品群', '设计评审', '客服反馈', '测试同步'][seed % 4], 18, 32);
  let y = 76;
  while (y < h - 70) {
    const right = rand() > 0.55;
    const bw = 110 + rand() * 150;
    const lines = rand() > 0.5 ? 2 : 1;
    const bh = 18 + lines * 20;
    const x = right ? w - bw - 54 : 54;
    ctx.fillStyle = right ? '#A1A1AA' : '#D4D4D8';
    rr(right ? w - 44 : 12, y, 32, 32, 6);
    ctx.fillStyle = right ? '#95EC69' : '#FFFFFF';
    rr(x, y, bw, bh, 8);
    ctx.fillStyle = 'rgba(0,0,0,0.5)';
    for (let l = 0; l < lines; l++) rr(x + 12, y + 13 + l * 20, bw - 24 - rand() * 36, 7, 3.5);
    y += bh + 20;
  }
  return canvas.toDataURL('image/png');
}

function imageMeta(id: string): ImageMeta {
  return { id, mimeType: 'image/png', sizeBytes: 84_000 };
}

// ─── Sample data ───

const { today, tomorrow } = localDateContext();
const at = (date: string, hm: string) => new Date(`${date}T${hm}:00`).toISOString();

const projects: Project[] = [
  { id: 'p-web', name: '官网重构', path: '/Users/me/Code/website', createdAt: at(today, '08:00'), updatedAt: at(today, '08:00') },
  { id: 'p-app', name: '小程序', path: '/Users/me/Code/miniapp', createdAt: at(today, '08:00'), updatedAt: at(today, '08:00') },
  { id: 'p-ds', name: '设计系统', path: '/Users/me/Code/design-system', createdAt: at(today, '08:00'), updatedAt: at(today, '08:00') },
];

const profile = (status: ProjectProfile['status'], summary: string, tech: string[]): ProjectProfile => ({
  status,
  summary,
  techStack: tech,
  modules: [
    { name: '页面', area: 'src/pages', keywords: ['登录', '首页', '价格'] },
    { name: '组件', area: 'src/components', keywords: ['按钮', '弹窗', '表单'] },
  ],
  uiKeywords: ['登录', '首页', '价格页', '暗色模式'],
  aliases: [],
  notes: '',
  profiledAt: at(today, '08:05'),
});

const profiles: Record<string, ProjectProfile> = {
  'p-web': profile('ready', '官网前台，Next.js + Tailwind，重点是营销页面与移动端适配。', ['Next.js', 'TypeScript', 'Tailwind']),
  'p-app': profile('ready', '微信小程序，原生框架 + TypeScript，覆盖下单与支付流程。', ['小程序', 'TypeScript']),
  'p-ds': profile('profiling', '', []),
};

const todo = (
  id: string,
  projectId: string,
  date: string,
  hm: string,
  text: string,
  status: TodoItem['assignmentStatus'],
  images: string[] = [],
  candidates: TodoItem['routeCandidates'] = [],
): TodoItem => ({
  id,
  projectId,
  targetDate: date,
  text,
  images: images.map(imageMeta),
  createdAt: at(date === tomorrow ? today : date, hm),
  updatedAt: at(date === tomorrow ? today : date, hm),
  assignmentStatus: status,
  routeCandidates: candidates,
  routeReason: status === 'auto_assigned' ? '提到了该项目的页面关键词' : '',
});

const todos: TodoItem[] = [
  todo('t1', 'p-web', today, '08:12', '产品群：登录页在 iPhone SE 上，提交按钮会被键盘挡住，周五前要修好。', 'manual', ['img-1']),
  todo('t2', 'p-web', today, '08:40', '设计评审：首页 Hero 标题字号改成 40，副标题行高 1.5，按钮圆角跟设计稿统一。', 'auto_assigned'),
  todo('t3', 'p-web', today, '09:05', '运营反馈：价格页的年付折扣标签没有显示，截图如下。', 'auto_assigned', ['img-2']),
  todo('t4', 'p-app', today, '09:30', '测试同学：订单列表下拉刷新时，偶尔会重复加载两页数据。', 'auto_assigned'),
  todo('t5', 'p-app', today, '10:02', '老板：小程序首页加一个「最近浏览」入口，先做静态版本，下周接数据。', 'manual'),
  todo('t6', '', today, '10:48', '数据看板的导出按钮点了没有反应。', 'needs_confirmation', [], [
    { projectId: 'p-web', projectName: '官网重构', confidence: 0.47, reason: '提到了按钮交互' },
    { projectId: 'p-ds', projectName: '设计系统', confidence: 0.33, reason: '可能是组件问题' },
  ]),
  todo('i1', 'p-web', tomorrow, '14:20', 'PM：明天上线前把 SEO 的 meta 描述补齐，首页、价格页、博客列表都要。', 'auto_assigned'),
  todo('i2', '', tomorrow, '15:02', '这个弹窗在暗色模式下文字看不清。', 'routing', ['img-3']),
  todo('i3', '', tomorrow, '15:40', '按钮组件的 loading 状态要和设计稿一致，转圈改成三个点。', 'needs_confirmation', [], [
    { projectId: 'p-ds', projectName: '设计系统', confidence: 0.58, reason: '提到了按钮组件' },
    { projectId: 'p-web', projectName: '官网重构', confidence: 0.41, reason: '官网使用了按钮组件' },
  ]),
  todo('i4', 'p-app', tomorrow, '16:05', '客服：用户反馈支付成功页偶尔白屏，附两张截图。', 'manual', ['img-4', 'img-5']),
];

const task = (id: string, title: string, prompt: string, extra: Partial<PlanTask> = {}): PlanTask => ({
  id,
  title,
  prompt,
  sourceIds: [],
  imageIds: [],
  dependencyIds: [],
  evidence: [],
  blocked: false,
  done: false,
  ...extra,
});

const longPrompt = `在 src/pages/login/LoginForm.tsx 中修复移动端键盘遮挡提交按钮的问题。

背景：
- iPhone SE（375×667）上，输入密码时软键盘弹起，固定在底部的「登录」按钮被遮挡。
- 截图见来源素材。

要求：
1. 使用 visualViewport 监听可视区域变化，键盘弹起时让表单滚动到按钮可见。
2. 不要改变桌面端布局；保持现有 Tailwind 断点。
3. 补充一个 Playwright 移动端用例，覆盖 375 宽度下按钮可点击。
4. 只修改登录相关文件，不要动全局样式。

完成后运行 pnpm test:e2e -- login 并确认通过。`;

const batches: Batch[] = [
  {
    runId: 'run-web-1',
    projectId: 'p-web',
    targetDate: today,
    inputRevision: 3,
    currentInputRevision: 3,
    createdAt: at(today, '07:30'),
    sourceImages: [imageMeta('img-1'), imageMeta('img-2')],
    readyTaskIds: ['w1', 'w2', 'w3'],
    plan: {
      projectSummary: '先处理影响转化的登录与价格页问题，再调整首页排版。',
      tasks: [
        task('w1', '修复登录页键盘遮挡提交按钮', longPrompt, {
          sourceIds: ['t1'],
          imageIds: ['img-1'],
          evidence: [{ path: 'src/pages/login/LoginForm.tsx', line: 88, note: '提交按钮 fixed 在底部' }],
          done: true,
        }),
        task('w2', '调整首页 Hero 标题与副标题排版', '在 src/components/home/Hero.tsx 中：\n- 标题字号改为 40px（移动端 32px），字距 -0.02em\n- 副标题行高改为 1.5\n- 保持现有动画不变', {
          sourceIds: ['t2'],
          evidence: [{ path: 'src/components/home/Hero.tsx', line: 24, note: '标题样式定义' }],
        }),
        task('w3', '恢复价格页年付折扣标签', '排查 src/pages/pricing/PlanCard.tsx 中年付折扣标签不显示的原因：\n- discount 字段为 0 时被当成 falsy 隐藏\n- 改为显式判断 undefined\n- 补充单元测试覆盖 0 折扣与无折扣', {
          sourceIds: ['t3'],
          imageIds: ['img-2'],
          dependencyIds: ['w1'],
          evidence: [
            { path: 'src/pages/pricing/PlanCard.tsx', line: 57, note: '折扣字段判断' },
            { path: 'src/lib/pricing.ts', line: 12, note: '折扣计算' },
          ],
        }),
        task('w4', '统一按钮圆角规范', '待确认圆角数值后，统一 src/components/ui/button.tsx 的圆角 token，并替换页面中的硬编码圆角。', {
          sourceIds: ['t1', 't2'],
          blocked: true,
        }),
      ],
      questions: [
        {
          id: 'q1',
          question: '按钮圆角统一为 8px，还是沿用设计稿里的 10px？',
          options: ['统一为 8px', '沿用设计稿 10px'],
          sourceIds: ['t2'],
          blockedTaskIds: ['w4'],
        },
      ],
      dispositions: [
        { todoId: 't1', taskIds: ['w1', 'w4'], questionIds: [] },
        { todoId: 't2', taskIds: ['w2', 'w4'], questionIds: ['q1'] },
        { todoId: 't3', taskIds: ['w3'], questionIds: [] },
      ],
    },
  },
  {
    runId: 'run-app-1',
    projectId: 'p-app',
    targetDate: today,
    inputRevision: 1,
    currentInputRevision: 2,
    createdAt: at(today, '07:31'),
    sourceImages: [],
    readyTaskIds: ['a1'],
    plan: {
      projectSummary: '',
      tasks: [
        task('a1', '修复订单列表重复分页加载', '在 pages/order/list.ts 中：onPullDownRefresh 时没有重置 page 与 loading 状态，导致与 onReachBottom 并发请求。请在刷新开始时重置分页并加请求锁。', {
          sourceIds: ['t4'],
          evidence: [{ path: 'pages/order/list.ts', line: 132, note: 'onPullDownRefresh 未重置页码' }],
        }),
      ],
      questions: [],
      dispositions: [{ todoId: 't4', taskIds: ['a1'], questionIds: [] }],
    },
  },
];

let settings: Settings = {
  baseUrl: '', hasApiKey: false, proxyMode: 'auto', proxyUrl: '', contextWindow: 0,
  codexPath: '',
  connectionMode: 'direct',
  model: '',
  consentGranted: false,
  nightlyEnabled: true,
  nightlyTime: '23:00',
  autoRouteEnabled: true,
  autoPlanTodayEnabled: false,
};

const history: PlanRun[] = [
  {
    id: 'run-web-1',
    projectId: 'p-web',
    targetDate: today,
    inputRevision: 3,
    state: 'succeeded',
    trigger: 'nightly',
    createdAt: at(today, '07:29'),
    startedAt: at(today, '07:29'),
    finishedAt: at(today, '07:30'),
    elapsedMs: 74_000,
    usage: { inputTokens: 18_400, cachedInputTokens: 6_000, outputTokens: 2_300 },
  },
];

// ─── Planning simulation ───

const liveRuns = new Map<string, number[]>();

function routeText(text: string): { projectId: string; confidence: number } | null {
  if (/官网|首页|价格|SEO|登录|博客/.test(text)) return { projectId: 'p-web', confidence: 0.86 };
  if (/小程序|订单|支付|下单/.test(text)) return { projectId: 'p-app', confidence: 0.82 };
  if (/组件|按钮|设计稿|token/.test(text)) return { projectId: 'p-ds', confidence: 0.64 };
  return null;
}

function buildBatch(projectId: string, date: string, runId: string): Batch {
  const inputs = todos.filter((t) => t.projectId === projectId && t.targetDate === date);
  const tasks = inputs.map((t, i) =>
    task(`${runId}-t${i}`, t.text.replace(/^[^：:]*[：:]/, '').split(/[，。,]/)[0].slice(0, 22) || '处理素材', `根据素材完成以下改动：\n${t.text}\n\n只修改相关文件，完成后运行测试。`, {
      sourceIds: [t.id],
      imageIds: t.images.map((im) => im.id),
      evidence: [{ path: 'src/index.ts', line: 10 + i * 7, note: '入口' }],
    }),
  );
  const rev = (revisions.get(`${projectId}::${date}`) ?? 1) as number;
  return {
    runId,
    projectId,
    targetDate: date,
    inputRevision: rev,
    currentInputRevision: rev,
    createdAt: new Date().toISOString(),
    sourceImages: inputs.flatMap((t) => t.images),
    readyTaskIds: tasks.map((t) => t.id),
    plan: {
      projectSummary: '按影响面排序，先修复线上问题，再处理体验优化。',
      tasks,
      questions: [],
      dispositions: inputs.map((t, i) => ({ todoId: t.id, taskIds: [tasks[i].id], questionIds: [] })),
    },
  };
}

const revisions = new Map<string, number>([
  [`p-web::${today}`, 3],
  [`p-app::${today}`, 2],
]);

function bumpRevision(projectId: string, date: string) {
  if (!projectId) return;
  const key = `${projectId}::${date}`;
  revisions.set(key, (revisions.get(key) ?? 1) + 1);
  for (const b of batches) if (b.projectId === projectId && b.targetDate === date) b.currentInputRevision = revisions.get(key)!;
}

function startRun(projectId: string, date: string): PlanRun {
  const run: PlanRun = {
    id: uid('run'),
    projectId,
    targetDate: date,
    inputRevision: revisions.get(`${projectId}::${date}`) ?? 1,
    state: 'queued',
    trigger: 'manual',
    createdAt: new Date().toISOString(),
    elapsedMs: 0,
    usage: { inputTokens: 0, cachedInputTokens: 0, outputTokens: 0 },
  };
  const stages: Array<{
    stage: string;
    ms: number;
    detail: string;
    stepKind: string;
    stepCount: number;
    filesRead: number;
  }> = [
    { stage: 'checkingRuntime', ms: 500, detail: '正在检查 Codex 运行环境与连接状态', stepKind: 'stage', stepCount: 0, filesRead: 0 },
    { stage: 'starting', ms: 1200, detail: '已扫描项目索引（28 个页面 / 19 个后端文件）', stepKind: 'list', stepCount: 0, filesRead: 0 },
    { stage: 'readingProject', ms: 2200, detail: '检索「筛选 / 重置」 · src/components', stepKind: 'search', stepCount: 1, filesRead: 0 },
    { stage: 'readingProject', ms: 3400, detail: '查看 components/FilterPanel.tsx (L1-120)', stepKind: 'read', stepCount: 2, filesRead: 2 },
    { stage: 'thinking', ms: 4600, detail: '核对重置查询条件与键盘焦点行为', stepKind: 'think', stepCount: 3, filesRead: 2 },
    { stage: 'generating', ms: 5800, detail: '正在输出结构化任务与执行 Prompt', stepKind: 'generate', stepCount: 3, filesRead: 2 },
    { stage: 'validating', ms: 7000, detail: '正在校验计划结构、依赖关系与引用证据', stepKind: 'stage', stepCount: 3, filesRead: 2 },
  ];
  const timers = stages.map((entry, idx) =>
    window.setTimeout(
      () =>
        emit('plan:progress', {
          runId: run.id,
          projectId,
          targetDate: date,
          stage: entry.stage,
          detail: entry.detail,
          stepKind: entry.stepKind,
          stepCount: entry.stepCount,
          filesRead: entry.filesRead,
          steps: stages.slice(0, idx + 1).map((s, si) => ({
            id: `mock-${si}`,
            kind: s.stepKind,
            label: s.detail,
            elapsedMs: s.ms,
            done: si < idx,
          })),
          elapsedMs: entry.ms,
          usage: { inputTokens: entry.ms * 3, cachedInputTokens: 0, outputTokens: entry.ms / 4 },
        }),
      entry.ms,
    ),
  );
  timers.push(
    window.setTimeout(() => {
      liveRuns.delete(run.id);
      const batch = buildBatch(projectId, date, run.id);
      const idx = batches.findIndex((b) => b.projectId === projectId && b.targetDate === date);
      if (idx >= 0) batches.splice(idx, 1);
      batches.push(batch);
      const done: PlanRun = { ...run, state: 'succeeded', elapsedMs: 8000, finishedAt: new Date().toISOString() };
      history.unshift(done);
      emit('plan:completed', { run: done, batch });
    }, 8000),
  );
  liveRuns.set(run.id, timers);
  history.unshift(run);
  return run;
}

// ─── Bindings ───

const find = (id: string) => {
  const t = todos.find((x) => x.id === id);
  if (!t) throw { code: 'not_found', message: '素材不存在' };
  return t;
};

const resolveDate = (targetDate: string, choice: string) =>
  targetDate || (choice === 'today' ? today : tomorrow);

function scheduleRoute(t: TodoItem, delay = 1400) {
  window.setTimeout(() => {
    const hit = routeText(t.text);
    if (hit && hit.confidence > 0.6) {
      t.projectId = hit.projectId;
      t.assignmentStatus = 'auto_assigned';
      t.routeReason = '提到了该项目的关键词';
      t.routeCandidates = [];
      bumpRevision(t.projectId, t.targetDate);
    } else {
      t.projectId = '';
      t.assignmentStatus = 'needs_confirmation';
      t.routeCandidates = projects.slice(0, 2).map((p, i) => ({
        projectId: p.id,
        projectName: p.name,
        confidence: 0.45 - i * 0.12,
        reason: '内容不够明确',
      }));
    }
    emit('todo:routed', t);
  }, delay);
}

const App = {
  GetDateContext: () => later({ today, tomorrow }),
  ListProjects: () => later(projects),
  CreateProject: (input: { name: string; path: string; prMode?: boolean }) => {
    const p: Project = { id: uid('p'), name: input.name, path: input.path, prMode: Boolean(input.prMode), createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() };
    projects.push(p);
    profiles[p.id] = profile('profiling', '', []);
    window.setTimeout(() => {
      profiles[p.id] = profile('ready', `${p.name} 项目，已读取目录结构。`, ['TypeScript']);
      emit('project:profile', { projectId: p.id, profile: profiles[p.id] });
    }, 3000);
    return later(p, 300);
  },
  UpdateProject: (id: string, input: { name: string; path: string; prMode?: boolean }) => {
    const p = projects.find((x) => x.id === id);
    if (!p) return fail('not_found', '项目不存在');
    Object.assign(p, input, { updatedAt: new Date().toISOString() });
    return later(p);
  },
  SetProjectPRMode: (id: string, enabled: boolean) => {
    const p = projects.find((x) => x.id === id);
    if (!p) return fail('not_found', '项目不存在');
    p.prMode = enabled;
    p.updatedAt = new Date().toISOString();
    emit('project:updated', p);
    return later(p);
  },
  DeleteProject: (id: string) => {
    const i = projects.findIndex((p) => p.id === id);
    if (i >= 0) projects.splice(i, 1);
    for (let k = todos.length - 1; k >= 0; k--) if (todos[k].projectId === id) todos.splice(k, 1);
    for (let k = batches.length - 1; k >= 0; k--) if (batches[k].projectId === id) batches.splice(k, 1);
    return later(undefined);
  },
  GetProjectProfile: (id: string) => later(profiles[id] ?? profile('pending', '', [])),
  RefreshProjectProfile: (id: string) => {
    profiles[id] = { ...(profiles[id] ?? profile('pending', '', [])), status: 'profiling' };
    window.setTimeout(() => {
      profiles[id] = { ...profiles[id], status: 'ready', profiledAt: new Date().toISOString() };
      emit('project:profile', { projectId: id, profile: profiles[id] });
    }, 2500);
    return later(profiles[id]);
  },
  UpdateProjectHints: (id: string, input: { aliases: string[]; notes: string }) => {
    profiles[id] = { ...profiles[id], aliases: input.aliases, notes: input.notes };
    return later(profiles[id]);
  },
  ListTodos: (projectId: string, date: string) => later(todos.filter((t) => t.projectId === projectId && t.targetDate === date)),
  ListTodosByDate: (date: string, projectId: string) =>
    later(todos.filter((t) => t.targetDate === date && (!projectId || t.projectId === projectId))),
  ListNeedsConfirmationTodos: () =>
    later(todos.filter((t) => t.assignmentStatus === 'needs_confirmation' || t.assignmentStatus === 'unassigned')),
  AddTodo: (input: { projectId: string; targetDate: string; dateChoice: string; text: string; images: Array<{ base64?: string }> }) => {
    const ids = input.images.map((img) => {
      const id = uid('img');
      if (img.base64) imageCache.set(id, img.base64);
      return id;
    });
    const t = todo(uid('t'), input.projectId, resolveDate(input.targetDate, input.dateChoice), '00:00', input.text, input.projectId ? 'manual' : 'routing', ids);
    t.createdAt = new Date().toISOString();
    todos.push(t);
    if (input.projectId) bumpRevision(input.projectId, t.targetDate);
    else scheduleRoute(t);
    return later(t, 220);
  },
  UpdateTodo: (id: string, input: { text: string; retainedImageIds: string[]; images: Array<{ base64?: string }> }) => {
    const t = find(id);
    const added = input.images.map((img) => {
      const nid = uid('img');
      if (img.base64) imageCache.set(nid, img.base64);
      return imageMeta(nid);
    });
    t.text = input.text;
    t.images = [...t.images.filter((im) => input.retainedImageIds.includes(im.id)), ...added];
    t.updatedAt = new Date().toISOString();
    bumpRevision(t.projectId, t.targetDate);
    return later(t);
  },
  DeleteTodo: (id: string) => {
    const i = todos.findIndex((t) => t.id === id);
    if (i >= 0) {
      bumpRevision(todos[i].projectId, todos[i].targetDate);
      todos.splice(i, 1);
    }
    return later(undefined);
  },
  MoveTodoDate: (id: string, input: { targetDate: string; dateChoice: string }) => {
    const t = find(id);
    bumpRevision(t.projectId, t.targetDate);
    t.targetDate = resolveDate(input.targetDate, input.dateChoice);
    bumpRevision(t.projectId, t.targetDate);
    return later(t);
  },
  AssignTodoProject: (id: string, projectId: string) => {
    const t = find(id);
    t.projectId = projectId;
    t.assignmentStatus = 'manual';
    t.routeCandidates = [];
    bumpRevision(projectId, t.targetDate);
    return later(t);
  },
  RetryRouteTodo: (id: string) => {
    const t = find(id);
    t.assignmentStatus = 'routing';
    scheduleRoute(t, 1200);
    return later(t);
  },
  GetImage: (id: string) => {
    let data = imageCache.get(id);
    if (!data) {
      data = drawChat(Number(id.replace(/\D/g, '')) || id.length);
      imageCache.set(id, data);
    }
    return later({ ...imageMeta(id), base64: data.replace(/^data:[^,]+,/, '') }, 60);
  },
  RunBatchPlan: (projectId: string, date: string) => {
    if (!settings.consentGranted) return fail('consent_required', 'Confirm what data is sent before planning.');
    return later(startRun(projectId, date), 160);
  },
  CancelRun: (runId: string) => {
    const timers = liveRuns.get(runId);
    if (!timers) return fail('not_found', 'This planning run is no longer active.');
    timers.forEach((t) => window.clearTimeout(t));
    liveRuns.delete(runId);
    const run = history.find((r) => r.id === runId);
    window.setTimeout(() => emit('plan:failed', { ...run, state: 'canceled', error: { code: 'canceled', message: 'Canceled.' } }), 200);
    return later(undefined);
  },
  GetLatestBatch: (projectId: string, date: string) =>
    later(batches.find((b) => b.projectId === projectId && b.targetDate === date) ?? null),
  ListBatchesByDate: (date: string) => later(batches.filter((b) => b.targetDate === date)),
  SetTaskDone: (taskId: string, done: boolean) => {
    for (const b of batches) {
      const t = b.plan.tasks.find((x) => x.id === taskId);
      if (t) {
        if (done && t.blocked) {
          return fail('conflict', 'A blocked task cannot be marked done.');
        }
        if (done && !t.done) {
          const maxOrder = b.plan.tasks.reduce(
            (max, x) => (x.done && (x.doneOrder ?? 0) > max ? (x.doneOrder ?? 0) : max),
            0,
          );
          t.done = true;
          t.doneOrder = maxOrder + 1;
        } else if (!done) {
          t.done = false;
          delete t.doneOrder;
        } else {
          t.done = true;
        }
        return later({ ...t }, 120);
      }
    }
    return fail('not_found', '任务不存在');
  },
  DeleteTask: (taskId: string) => {
    for (const b of batches) {
      if (b.plan.tasks.some((x) => x.id === taskId)) {
        b.plan.tasks = b.plan.tasks.filter((x) => x.id !== taskId);
        b.readyTaskIds = b.readyTaskIds.filter((id) => id !== taskId);
        b.plan.questions = b.plan.questions
          .map((q) => ({ ...q, blockedTaskIds: q.blockedTaskIds.filter((id) => id !== taskId) }))
          .filter((q) => q.blockedTaskIds.length > 0);
        return later(b, 120);
      }
    }
    return fail('not_found', '任务不存在');
  },
  DeferTaskToDate: (taskId: string) => {
    for (const b of batches) {
      const t = b.plan.tasks.find((x) => x.id === taskId);
      if (t) {
        const created = todo(uid('t'), b.projectId, tomorrow, '00:00', `顺延：${t.title}`, 'manual');
        created.createdAt = new Date().toISOString();
        todos.push(created);
        return later(created);
      }
    }
    return fail('not_found', '任务不存在');
  },
  DeferTaskToPlan: (taskId: string) => {
    for (const b of batches) {
      const t = b.plan.tasks.find((x) => x.id === taskId);
      if (t) {
        b.plan.tasks = b.plan.tasks.filter((x) => x.id !== taskId);
        b.readyTaskIds = b.readyTaskIds.filter((id) => id !== taskId);
        return later(b, 120);
      }
    }
    return fail('not_found', '任务不存在');
  },
  ListActiveRuns: () => later(history.filter((r) => r.state === 'queued' || r.state === 'running')),
  ListRecentRuns: (projectId: string) => later(history.filter((r) => r.projectId === projectId)),
  GetQueueSnapshot: () => later({ active: null, items: [] }),
  RunQueueItemNow: () => later({ active: null, items: [] }),
  CancelQueueItem: () => later({ active: null, items: [] }),
  GetSettings: () => later(settings),
  UpdateSettings: (input: Settings & { apiKey?: string; removeApiKey?: boolean; confirmDataTransfer: boolean }) => {
    const { confirmDataTransfer: _ignored, apiKey, removeApiKey, ...rest } = input;
    void _ignored;
    settings = { ...rest, hasApiKey: Boolean(apiKey) || (!removeApiKey && settings.baseUrl === rest.baseUrl && settings.hasApiKey) };
    return later(settings, 200);
  },
  DetectCodexRuntime: () => later({ path: '/usr/local/bin/codex', version: 'mock', source: 'path' }, 300),
  DetectMagpie: () => fail('gateway_unavailable', 'Magpie is not running.'),
  GetCodexAuthStatus: () => later({ signedIn: true, source: 'local_codex' }),
  ListDirectModels: () =>
    later([
      { id: 'mock-model-a', displayName: '示例模型 A', description: '预览用占位数据', isDefault: true },
      { id: 'mock-model-b', displayName: '示例模型 B', description: '预览用占位数据', isDefault: false },
    ]),
  StartCodexLogin: () => later({ state: 'signedIn' }),
  DetectLocalProxy: () => later(''),
  CancelConnectionCheck: () => later(undefined),
  CheckConnection: () => later({ path: '/usr/local/bin/codex', version: 'mock', source: 'path' }, 600),
  TestPlannerConnection: () => later({ path: '/usr/local/bin/codex', version: 'mock', source: 'path' }, 600),
  ToggleQuickCapture: () => later(undefined),
  PickProjectDirectory: () => later('/Users/me/Code/new-project'),
  PickCodexExecutable: () => later('/usr/local/bin/codex'),
  PickImageFiles: () => later([] as string[]),
  UpdateTaskCompletionMeta: (taskId: string, prNumber: string, prUrl: string, note: string) => {
    for (const b of batches) {
      const t = b.plan.tasks.find((x) => x.id === taskId);
      if (t) {
        t.prNumber = prNumber;
        t.prUrl = prUrl;
        t.completionNote = note;
        emit('plan:updated', b);
        return later(b, 80);
      }
    }
    return fail('not_found', '任务不存在');
  },
  GetControlStatus: () => later({ running: true, url: 'http://127.0.0.1:0', controlFile: '~/.mornstack/control.json' }),
  InstallAISkill: (target: string) => later({ target, path: `~/.${target}/skills/mornstack` }, 120),
  GetAISkillInstallPrompt: () =>
    later(
      '请帮我安装并配置本地的 Mornstack AI Skill（源目录：~/.mornstack/skills/mornstack），完成后运行 python3 "~/.mornstack/skills/mornstack/scripts/mornstack.py" projects 测试连通性。',
      60,
    ),
  OpenExternalURL: (url: string) => {
    window.open(url, '_blank');
    return later(undefined);
  },
};

export function installMockBackend() {
  // `?empty` previews the first-run state (no projects, no materials).
  if (new URLSearchParams(window.location.search).has('empty')) {
    projects.length = 0;
    todos.length = 0;
    batches.length = 0;
    history.length = 0;
  }
  const w = window as unknown as Record<string, unknown>;
  w.go = { main: { App } };
  const runtime: Record<string, unknown> = {
    EventsOnMultiple: (name: string, cb: (payload: unknown) => void, max: number) => {
      const entry: Listener = { cb, remaining: max };
      if (!listeners.has(name)) listeners.set(name, new Set());
      listeners.get(name)!.add(entry);
      return () => listeners.get(name)?.delete(entry);
    },
    EventsOff: (...names: string[]) => names.forEach((n) => listeners.delete(n)),
    EventsOffAll: () => listeners.clear(),
    EventsEmit: (name: string, payload: unknown) => emit(name, payload),
    ClipboardSetText: async (text: string) => {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch {
        return false;
      }
    },
  };
  w.runtime = new Proxy(runtime, {
    get: (target, key: string) => target[key] ?? (() => undefined),
  });
  // Keep the routing demo alive for the item that starts in "归类中".
  const pending = todos.find((t) => t.assignmentStatus === 'routing');
  if (pending) scheduleRoute(pending, 2600);
}

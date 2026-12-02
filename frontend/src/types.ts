export type ErrorCode =
  | 'invalid_input'
  | 'not_found'
  | 'conflict'
  | 'consent_required'
  | 'no_todos'
  | 'codex_not_found'
  | 'sandbox_unsupported'
  | 'login_required'
  | 'gateway_unavailable'
  | 'model_unavailable'
  | 'rate_limited'
  | 'run_failed'
  | 'invalid_plan'
  | 'input_too_large'
  | 'timed_out'
  | 'canceled'
  | 'superseded'
  | 'interrupted'
  | 'pr_required'
  | 'internal'
  | string;

export interface BackendError {
  code: ErrorCode;
  message: string;
}

export interface DateContext {
  today: string;
  tomorrow: string;
}

export interface Project {
  id: string;
  name: string;
  path: string;
  prMode?: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface ProjectInput {
  name: string;
  path: string;
  prMode?: boolean;
}

export type ProfileStatus = 'pending' | 'profiling' | 'ready' | 'failed';

export interface ProfileModule {
  name: string;
  area: string;
  keywords: string[];
}

export interface ProjectHintsInput {
  aliases: string[];
  notes: string;
}

export interface ProjectProfile {
  status: ProfileStatus;
  summary: string;
  techStack: string[];
  modules: ProfileModule[];
  uiKeywords: string[];
  aliases: string[];
  notes: string;
  knowledge?: string[];
  learningCount?: number;
  lastLearnedAt?: string;
  profiledAt?: string;
  profiledCommit?: string;
  stale?: boolean;
  notesOrganizedDate?: string;
  error?: BackendError;
}

export interface ProjectProfileEvent {
  projectId: string;
  profile: ProjectProfile;
}

export type DateChoice = '' | 'today' | 'tomorrow';

export interface ImageInput {
  path?: string;
  base64?: string;
}

export interface ImageMeta {
  id: string;
  mimeType: string;
  sizeBytes: number;
}

export interface ImageData extends ImageMeta {
  base64: string;
}

export type AssignmentStatus =
  | 'manual'
  | 'unassigned'
  | 'routing'
  | 'auto_assigned'
  | 'needs_confirmation';

export interface RouteCandidate {
  projectId: string;
  projectName: string;
  confidence: number;
  reason: string;
}

export interface TodoItem {
  id: string;
  projectId: string;
  targetDate: string;
  text: string;
  images: ImageMeta[];
  targetTaskIds?: string[];
  createdAt: string;
  updatedAt: string;
  assignmentStatus: AssignmentStatus;
  routeCandidates: RouteCandidate[];
  routeReason: string;
}

export interface AddTodoInput {
  projectId: string;
  targetDate: string;
  dateChoice: DateChoice;
  text: string;
  images: ImageInput[];
  targetTaskIds?: string[];
}

export interface AskTaskInput {
  projectId: string;
  targetDate: string;
  targetTaskIds: string[];
  question: string;
  images: ImageInput[];
}

export interface AdjustTasksResult {
  todo: TodoItem;
  run: PlanRun;
}

export interface TaskQA {
  archived?: boolean;
  id: string;
  question: string;
  answer: string;
  suggestedAdjustment?: string;
  evidence?: Evidence[];
  createdAt: string;
}

export interface MentionTaskOption {
  id: string;
  number: number;
  title: string;
  projectId: string;
  projectName: string;
  blocked: boolean;
}

export interface UpdateTodoInput {
  text: string;
  retainedImageIds: string[];
  images: ImageInput[];
}

export interface MoveTodoInput {
  targetDate: string;
  dateChoice: DateChoice;
}

export type ConnectionMode = 'direct' | 'magpie' | 'custom' | 'api';
export type ProxyMode = 'off' | 'auto' | 'manual';

export interface Settings {
  baseUrl: string;
  hasApiKey: boolean;
  proxyMode: ProxyMode;
  proxyUrl: string;
  contextWindow: number;
  codexPath: string;
  connectionMode: ConnectionMode;
  model: string;
  consentGranted: boolean;
  nightlyEnabled: boolean;
  nightlyTime: string;
  autoRouteEnabled: boolean;
  autoPlanTodayEnabled: boolean;
}

export interface SettingsInput extends Settings {
  apiKey?: string;
  removeApiKey?: boolean;
  confirmDataTransfer: boolean;
}

export interface RuntimeInfo {
  path: string;
  version: string;
  source: string;
}

export interface AuthStatus {
  signedIn: boolean;
  source: 'local_codex' | 'mornstack' | 'none' | string;
}

export interface ModelOption {
  id: string;
  displayName: string;
  description?: string;
  isDefault: boolean;
}

export interface GatewayInfo {
  baseUrl: string;
  version: string;
  models: string[];
}

export interface LoginStatus {
  state: 'starting' | 'waitingForBrowser' | 'signedIn' | 'failed' | string;
  url?: string;
  error?: BackendError;
}

export type RunTrigger = 'manual' | 'nightly' | 'auto_today';
export type RunState = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled' | 'superseded';

export interface Usage {
  inputTokens: number;
  cachedInputTokens: number;
  outputTokens: number;
}

export interface PlanRun {
  id: string;
  projectId: string;
  targetDate: string;
  inputRevision: number;
  state: RunState;
  trigger: RunTrigger;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  elapsedMs: number;
  usage: Usage;
  error?: BackendError;
}

export interface ProgressStep {
  id: string;
  kind: 'stage' | 'search' | 'read' | 'list' | 'think' | 'generate' | string;
  label: string;
  elapsedMs: number;
  done: boolean;
}

export interface ProgressEvent {
  runId: string;
  projectId: string;
  targetDate: string;
  stage:
    | 'queued'
    | 'checkingRuntime'
    | 'starting'
    | 'planning'
    | 'readingProject'
    | 'thinking'
    | 'generating'
    | 'validating'
    | string;
  detail?: string;
  stepKind?: string;
  stepCount?: number;
  filesRead?: number;
  steps?: ProgressStep[];
  elapsedMs: number;
  usage: Usage;
}

export interface Evidence {
  path: string;
  line: number;
  note: string;
}

export interface RelatedTaskRef {
  taskId: string;
  number?: number;
  targetDate?: string;
  title?: string;
  reason: string;
}

export interface PlanTask {
  id: string;
  number?: number;
  title: string;
  prompt: string;
  sourceIds: string[];
  imageIds: string[];
  dependencyIds: string[];
  evidence: Evidence[];
  discussions?: TaskQA[];
  relatedTasks?: RelatedTaskRef[];
  blocked: boolean;
  done: boolean;
  doneOrder?: number;
  prNumber?: string;
  prUrl?: string;
  completionNote?: string;
  completedBy?: string;
  completedAt?: string;
  carriedFrom?: string;
}

export interface PlanQuestion {
  id: string;
  question: string;
  basis?: string;
  options?: string[];
  answer?: string;
  sourceIds: string[];
  blockedTaskIds: string[];
}

export interface AnswerQuestionInput {
  answer: string;
  images: ImageInput[];
  rememberRule: boolean;
}

export interface PlanDisposition {
  todoId: string;
  taskIds: string[];
  questionIds: string[];
}

export interface PlanBody {
  projectSummary: string;
  tasks: PlanTask[];
  questions: PlanQuestion[];
  dispositions: PlanDisposition[];
}

export interface Batch {
  runId: string;
  projectId: string;
  targetDate: string;
  inputRevision: number;
  currentInputRevision: number;
  createdAt: string;
  plan: PlanBody;
  sourceImages: ImageMeta[];
  readyTaskIds: string[];
}

export interface CompletionEvent {
  run: PlanRun;
  batch: Batch;
}

export interface PendingImageDraft {
  id: string;
  previewUrl: string;
  name: string;
  input: ImageInput;
}

export type QueueItemKind = 'route' | 'plan' | 'profile' | 'task_qa' | 'today_delay';
export type QueueItemState = 'running' | 'queued' | 'blocked' | 'waiting';

export interface QueueItem {
  id: string;
  kind: QueueItemKind;
  state: QueueItemState;
  title: string;
  projectId?: string;
  targetDate?: string;
  trigger?: RunTrigger;
  stage?: string;
  detail?: string;
  stepCount?: number;
  filesRead?: number;
  startedAt?: string;
  dueAt?: string;
  blockedReason?: string;
  prioritized?: boolean;
  canRunNow: boolean;
  canCancel: boolean;
}

export interface QueueSnapshot {
  active: QueueItem | null;
  items: QueueItem[];
}

export interface StorageStats {
  databaseBytes: number;
  imageCount: number;
  imageBytes: number;
  oldTodoCount: number;
  oldPlanCount: number;
  oldRunCount: number;
}

export interface CleanupResult {
  deletedTodos: number;
  deletedPlans: number;
  deletedRuns: number;
  reclaimedBytes: number;
}

export interface ControlStatus {
  running: boolean;
  url?: string;
  controlFile?: string;
}

export interface SkillInstallResult {
  target: string;
  path: string;
}

import * as AppBindings from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import type {
  AddTodoInput,
  AdjustTasksResult,
  AnswerQuestionInput,
  AskTaskInput,
  AuthStatus,
  Batch,
  CleanupResult,
  CompletionEvent,
  ControlStatus,
  DateContext,
  GatewayInfo,
  ImageData,
  LoginStatus,
  ModelOption,
  MoveTodoInput,
  PlanRun,
  PlanTask,
  ProgressEvent,
  Project,
  ProjectHintsInput,
  ProjectInput,
  ProjectProfile,
  ProjectProfileEvent,
  QueueSnapshot,
  RuntimeInfo,
  Settings,
  SettingsInput,
  SkillInstallResult,
  StorageStats,
  TodoItem,
  UpdateTodoInput,
} from '../types';

export const EVENTS = {
  planProgress: 'plan:progress',
  planCompleted: 'plan:completed',
  planUpdated: 'plan:updated',
  planFailed: 'plan:failed',
  loginStatus: 'login:status',
  projectProfile: 'project:profile',
  projectUpdated: 'project:updated',
  todoRouted: 'todo:routed',
  todoCreated: 'todo:created',
  queueUpdated: 'queue:updated',
} as const;

export const api = {
  getDateContext: (): Promise<DateContext> => AppBindings.GetDateContext(),

  listProjects: async (): Promise<Project[]> => {
    const res = await AppBindings.ListProjects();
    return (res ?? []) as unknown as Project[];
  },

  createProject: async (input: ProjectInput): Promise<Project> => {
    const res = await AppBindings.CreateProject(model.ProjectInput.createFrom(input));
    return res as unknown as Project;
  },

  updateProject: async (projectId: string, input: ProjectInput): Promise<Project> => {
    const res = await AppBindings.UpdateProject(projectId, model.ProjectInput.createFrom(input));
    return res as unknown as Project;
  },

  setProjectPRMode: async (projectId: string, enabled: boolean): Promise<Project> => {
    const res = await AppBindings.SetProjectPRMode(projectId, enabled);
    return res as unknown as Project;
  },

  deleteProject: (projectId: string): Promise<void> => AppBindings.DeleteProject(projectId),

  getProjectProfile: async (projectId: string): Promise<ProjectProfile> => {
    const res = await AppBindings.GetProjectProfile(projectId);
    return res as unknown as ProjectProfile;
  },

  refreshProjectProfile: async (projectId: string): Promise<ProjectProfile> => {
    const res = await AppBindings.RefreshProjectProfile(projectId);
    return res as unknown as ProjectProfile;
  },

  updateProjectHints: async (projectId: string, input: ProjectHintsInput): Promise<ProjectProfile> => {
    const res = await AppBindings.UpdateProjectHints(projectId, model.ProjectHintsInput.createFrom(input));
    return res as unknown as ProjectProfile;
  },

  updateProjectKnowledge: async (projectId: string, knowledge: string[]): Promise<ProjectProfile> => {
    const res = await AppBindings.UpdateProjectKnowledge(projectId, knowledge);
    return res as unknown as ProjectProfile;
  },

  appendProjectMemory: async (projectId: string, rule: string): Promise<ProjectProfile> => {
    const res = await AppBindings.AppendProjectMemory(projectId, rule);
    return res as unknown as ProjectProfile;
  },

  listTodos: async (projectId: string, targetDate: string): Promise<TodoItem[]> => {
    const res = await AppBindings.ListTodos(projectId, targetDate);
    return (res ?? []) as unknown as TodoItem[];
  },

  listTodosByDate: async (targetDate: string, projectId: string): Promise<TodoItem[]> => {
    const res = await AppBindings.ListTodosByDate(targetDate, projectId);
    return (res ?? []) as unknown as TodoItem[];
  },

  listNeedsConfirmationTodos: async (): Promise<TodoItem[]> => {
    const res = await AppBindings.ListNeedsConfirmationTodos();
    return (res ?? []) as unknown as TodoItem[];
  },

  addTodo: async (input: AddTodoInput): Promise<TodoItem> => {
    const payload = model.AddTodoInput.createFrom({
      projectId: input.projectId,
      targetDate: input.targetDate,
      dateChoice: input.dateChoice,
      text: input.text,
      images: input.images.map((img) => ({ path: img.path ?? '', base64: img.base64 ?? '' })),
      targetTaskIds: input.targetTaskIds ?? [],
    });
    const res = await AppBindings.AddTodo(payload);
    return res as unknown as TodoItem;
  },

  adjustTasks: async (input: AddTodoInput): Promise<AdjustTasksResult> => {
    const payload = model.AddTodoInput.createFrom({
      projectId: input.projectId,
      targetDate: input.targetDate,
      dateChoice: input.dateChoice,
      text: input.text,
      images: input.images.map((img) => ({ path: img.path ?? '', base64: img.base64 ?? '' })),
      targetTaskIds: input.targetTaskIds ?? [],
    });
    const res = await AppBindings.AdjustTasks(payload);
    return res as unknown as AdjustTasksResult;
  },

  askTaskQuestion: async (input: AskTaskInput): Promise<Batch> => {
    const payload = model.AskTaskInput.createFrom({
      projectId: input.projectId,
      targetDate: input.targetDate,
      targetTaskIds: input.targetTaskIds,
      question: input.question,
      images: input.images.map((img) => ({ path: img.path ?? '', base64: img.base64 ?? '' })),
    });
    const res = await AppBindings.AskTaskQuestion(payload);
    return res as unknown as Batch;
  },

  updateTodo: async (todoId: string, input: UpdateTodoInput): Promise<TodoItem> => {
    const payload = model.UpdateTodoInput.createFrom({
      text: input.text,
      retainedImageIds: input.retainedImageIds,
      images: input.images.map((img) => ({ path: img.path ?? '', base64: img.base64 ?? '' })),
    });
    const res = await AppBindings.UpdateTodo(todoId, payload);
    return res as unknown as TodoItem;
  },

  deleteTodo: (todoId: string): Promise<void> => AppBindings.DeleteTodo(todoId),

  moveTodoDate: async (todoId: string, input: MoveTodoInput): Promise<TodoItem> => {
    const payload = model.MoveTodoInput.createFrom(input);
    const res = await AppBindings.MoveTodoDate(todoId, payload);
    return res as unknown as TodoItem;
  },

  assignTodoProject: async (
    todoId: string,
    projectId: string,
    addAliasHint = '',
  ): Promise<TodoItem> => {
    const res = await AppBindings.AssignTodoProject(todoId, projectId, addAliasHint);
    return res as unknown as TodoItem;
  },

  retryRouteTodo: async (todoId: string): Promise<TodoItem> => {
    const res = await AppBindings.RetryRouteTodo(todoId);
    return res as unknown as TodoItem;
  },

  getImage: async (imageId: string): Promise<ImageData> => {
    const res = await AppBindings.GetImage(imageId);
    return res as unknown as ImageData;
  },

  runBatchPlan: async (projectId: string, targetDate: string): Promise<PlanRun> => {
    const res = await AppBindings.RunBatchPlan(projectId, targetDate);
    return res as unknown as PlanRun;
  },

  replanBatch: async (projectId: string, targetDate: string, includeCarried: boolean): Promise<PlanRun> => {
    const res = await AppBindings.ReplanBatch(projectId, targetDate, includeCarried);
    return res as unknown as PlanRun;
  },

  cancelRun: (runId: string): Promise<void> => AppBindings.CancelRun(runId),

  getLatestBatch: async (projectId: string, targetDate: string): Promise<Batch | null> => {
    const res = await AppBindings.GetLatestBatch(projectId, targetDate);
    return (res ?? null) as unknown as Batch | null;
  },

  listBatchesByDate: async (targetDate: string): Promise<Batch[]> => {
    const res = await AppBindings.ListBatchesByDate(targetDate);
    return (res ?? []) as unknown as Batch[];
  },

  setTaskDone: async (taskId: string, done: boolean): Promise<PlanTask> => {
    const res = await AppBindings.SetTaskDone(taskId, done);
    return res as unknown as PlanTask;
  },

  updateTaskCompletionMeta: async (
    taskId: string,
    prNumber: string,
    prUrl: string,
    note: string,
  ): Promise<Batch> => {
    const res = await AppBindings.UpdateTaskCompletionMeta(taskId, prNumber, prUrl, note);
    return res as unknown as Batch;
  },

  getControlStatus: async (): Promise<ControlStatus> => {
    const res = await AppBindings.GetControlStatus();
    return res as unknown as ControlStatus;
  },

  installAISkill: async (target: string): Promise<SkillInstallResult> => {
    const res = await AppBindings.InstallAISkill(target);
    return res as unknown as SkillInstallResult;
  },

  getAISkillInstallPrompt: (): Promise<string> => AppBindings.GetAISkillInstallPrompt(),

  deleteTask: async (taskId: string): Promise<Batch> => {
    const res = await AppBindings.DeleteTask(taskId);
    return res as unknown as Batch;
  },

  answerQuestion: async (questionId: string, input: AnswerQuestionInput): Promise<Batch> => {
    const payload = model.AnswerQuestionInput.createFrom({
      answer: input.answer,
      images: input.images.map((img) => ({ path: img.path ?? '', base64: img.base64 ?? '' })),
      rememberRule: input.rememberRule,
    });
    const res = await AppBindings.AnswerQuestion(questionId, payload);
    return res as unknown as Batch;
  },

  dismissQuestion: async (questionId: string): Promise<Batch> => {
    const res = await AppBindings.DismissQuestion(questionId);
    return res as unknown as Batch;
  },

  deferTaskToDate: async (taskId: string, input: MoveTodoInput): Promise<TodoItem> => {
    const res = await AppBindings.DeferTaskToDate(taskId, model.MoveTodoInput.createFrom(input));
    return res as unknown as TodoItem;
  },

  deferTaskToPlan: async (taskId: string, input: MoveTodoInput): Promise<Batch> => {
    const res = await AppBindings.DeferTaskToPlan(taskId, model.MoveTodoInput.createFrom(input));
    return res as unknown as Batch;
  },

  listActiveRuns: async (): Promise<PlanRun[]> =>
    (await AppBindings.ListActiveRuns() ?? []) as unknown as PlanRun[],
  listRecentRuns: async (projectId: string): Promise<PlanRun[]> => {
    const res = await AppBindings.ListRecentRuns(projectId);
    return (res ?? []) as unknown as PlanRun[];
  },

  getQueueSnapshot: async (): Promise<QueueSnapshot> => {
    const res = await AppBindings.GetQueueSnapshot();
    const raw = (res ?? { active: null, items: [] }) as unknown as QueueSnapshot;
    return { active: raw.active ?? null, items: raw.items ?? [] };
  },

  runQueueItemNow: async (itemId: string): Promise<QueueSnapshot> => {
    const res = await AppBindings.RunQueueItemNow(itemId);
    const raw = (res ?? { active: null, items: [] }) as unknown as QueueSnapshot;
    return { active: raw.active ?? null, items: raw.items ?? [] };
  },

  cancelQueueItem: async (itemId: string): Promise<QueueSnapshot> => {
    const res = await AppBindings.CancelQueueItem(itemId);
    const raw = (res ?? { active: null, items: [] }) as unknown as QueueSnapshot;
    return { active: raw.active ?? null, items: raw.items ?? [] };
  },

  getSettings: async (): Promise<Settings> => {
    const res = await AppBindings.GetSettings();
    return res as unknown as Settings;
  },

  updateSettings: async (input: SettingsInput): Promise<Settings> => {
    const res = await AppBindings.UpdateSettings(model.SettingsInput.createFrom(input));
    return res as unknown as Settings;
  },

  detectCodexRuntime: async (): Promise<RuntimeInfo> => {
    const res = await AppBindings.DetectCodexRuntime();
    return res as unknown as RuntimeInfo;
  },

  detectMagpie: async (): Promise<GatewayInfo> => {
    const res = await AppBindings.DetectMagpie();
    return res as unknown as GatewayInfo;
  },

  getCodexAuthStatus: async (): Promise<AuthStatus> => {
    const res = await AppBindings.GetCodexAuthStatus();
    return res as unknown as AuthStatus;
  },

  listDirectModels: async (): Promise<ModelOption[]> => {
    const res = await AppBindings.ListDirectModels();
    return (res ?? []) as unknown as ModelOption[];
  },

  startCodexLogin: async (): Promise<LoginStatus> => {
    const res = await AppBindings.StartCodexLogin();
    return res as unknown as LoginStatus;
  },

  detectLocalProxy: () => AppBindings.DetectLocalProxy(),
  checkConnection: async (id: string, draft: SettingsInput): Promise<RuntimeInfo> =>
    AppBindings.CheckConnection(id, model.SettingsInput.createFrom(draft)),
  cancelConnectionCheck: (id: string) => AppBindings.CancelConnectionCheck(id),

  testPlannerConnection: async (): Promise<RuntimeInfo> => {
    const res = await AppBindings.TestPlannerConnection();
    return res as unknown as RuntimeInfo;
  },

  getStorageStats: async (retentionDays: number): Promise<StorageStats> => {
    const res = await AppBindings.GetStorageStats(retentionDays);
    return res as unknown as StorageStats;
  },

  cleanupHistory: async (retentionDays: number): Promise<CleanupResult> => {
    const res = await AppBindings.CleanupHistory(retentionDays);
    return res as unknown as CleanupResult;
  },

  toggleQuickCapture: (): Promise<void> => AppBindings.ToggleQuickCapture(),
  pickProjectDirectory: (): Promise<string> => AppBindings.PickProjectDirectory(),
  pickCodexExecutable: (): Promise<string> => AppBindings.PickCodexExecutable(),
  pickImageFiles: (): Promise<string[]> => AppBindings.PickImageFiles(),
  openExternalURL: (url: string): Promise<void> => AppBindings.OpenExternalURL(url),

  saveWindowState: (): Promise<void> => AppBindings.SaveWindowState(),
};

export function subscribeEvents(handlers: {
  onProgress?: (event: ProgressEvent) => void;
  onCompleted?: (event: CompletionEvent) => void;
  onPlanUpdated?: (batch: Batch) => void;
  onFailed?: (run: PlanRun) => void;
  onLoginStatus?: (status: LoginStatus) => void;
  onProjectProfile?: (event: ProjectProfileEvent) => void;
  onProjectUpdated?: (project: Project) => void;
  onTodoRouted?: (todo: TodoItem) => void;
  onTodoCreated?: (todo: TodoItem) => void;
  onQueueUpdated?: (snapshot: QueueSnapshot) => void;
}): () => void {
  const unsubs: Array<() => void> = [];
  if (handlers.onProgress) {
    unsubs.push(EventsOn(EVENTS.planProgress, (payload: ProgressEvent) => handlers.onProgress?.(payload)));
  }
  if (handlers.onCompleted) {
    unsubs.push(EventsOn(EVENTS.planCompleted, (payload: CompletionEvent) => handlers.onCompleted?.(payload)));
  }
  if (handlers.onPlanUpdated) {
    unsubs.push(EventsOn(EVENTS.planUpdated, (payload: Batch) => handlers.onPlanUpdated?.(payload)));
  }
  if (handlers.onFailed) {
    unsubs.push(EventsOn(EVENTS.planFailed, (payload: PlanRun) => handlers.onFailed?.(payload)));
  }
  if (handlers.onLoginStatus) {
    unsubs.push(EventsOn(EVENTS.loginStatus, (payload: LoginStatus) => handlers.onLoginStatus?.(payload)));
  }
  if (handlers.onProjectProfile) {
    unsubs.push(
      EventsOn(EVENTS.projectProfile, (payload: ProjectProfileEvent) => handlers.onProjectProfile?.(payload)),
    );
  }
  if (handlers.onProjectUpdated) {
    unsubs.push(EventsOn(EVENTS.projectUpdated, (payload: Project) => handlers.onProjectUpdated?.(payload)));
  }
  if (handlers.onTodoRouted) {
    unsubs.push(EventsOn(EVENTS.todoRouted, (payload: TodoItem) => handlers.onTodoRouted?.(payload)));
  }
  if (handlers.onTodoCreated) {
    unsubs.push(EventsOn(EVENTS.todoCreated, (payload: TodoItem) => handlers.onTodoCreated?.(payload)));
  }
  if (handlers.onQueueUpdated) {
    unsubs.push(
      EventsOn(EVENTS.queueUpdated, (payload: QueueSnapshot) =>
        handlers.onQueueUpdated?.({ active: payload?.active ?? null, items: payload?.items ?? [] }),
      ),
    );
  }
  return () => {
    for (const off of unsubs) off();
  };
}

# Wails 对接：Mornstack v0.1 后端

Wails 启动时创建一个 `service.New(service.Options{Emit: ...})`；在 `Emit` 中调用 `runtime.EventsEmit(appCtx, topic, payload)`。正常退出时调用 `Close()`，它会取消等候和正在运行的规划并写入终态。回调可能来自后台协程，不要阻塞，也不要在回调内调用 `Close()`。把以下方法转接为 Wails bindings；含 `context.Context` 的方法由 Go adapter 注入上下文，不向 React 暴露该参数。

默认数据目录是 `~/Library/Application Support/Mornstack`，内容包括 `mornstack.db`、`images/` 和独立的 `codex-home/`。测试可以通过 `Options.DataDir` 或 `Options.DatabasePath` 指定隔离路径。

## Facade

返回错误使用 `*model.Error`（`code`、`message`）。若 adapter 需把错误透传给 JS 作为结构化值，可用 `model.PublicError(err)` 提取它；直接返回 Go `error` 通常只保留错误字符串。

| 工作 | 方法 |
|---|---|
| 项目 | `ListProjects() → []Project` · `CreateProject(ProjectInput) → Project` · `UpdateProject(projectId, ProjectInput) → Project` · `DeleteProject(projectId)` |
| 待办 | `ListTodos(projectId, targetDate) → []TodoItem` · `AddTodo(AddTodoInput) → TodoItem` · `UpdateTodo(todoId, UpdateTodoInput) → TodoItem` · `DeleteTodo(todoId)` · `MoveTodoDate(todoId, MoveTodoInput) → TodoItem` |
| 截图 | `GetImage(imageId) → ImageData`，用 `data:${mimeType};base64,${base64}` 渲染 |
| 规划 | `RunBatchPlan(ctx, projectId, targetDate) → PlanRun` · `CancelRun(runId)` · `GetLatestBatch(projectId, targetDate) → Batch 或 null` · `SetTaskDone(taskId, done) → Task` · `ListActiveRuns() → []PlanRun` · `ListRecentRuns(projectId) → []PlanRun` |
| 设置 | `GetSettings() → Settings` · `UpdateSettings(SettingsInput) → Settings` · `DetectCodexRuntime() → Runtime` · `DetectMagpie() → Gateway` · `StartCodexLogin(ctx) → LoginStatus` · `TestPlannerConnection(ctx) → Runtime` |

- **采集**：`AddTodo` 和 `MoveTodoDate` 的 `targetDate`（`YYYY-MM-DD`）与 `dateChoice`（`today` 或 `tomorrow`）二选一。截图接受 `{path}` 或 `{base64}`（支持 Data URL），格式为 PNG / JPEG / GIF；更新时传要保留的 `retainedImageIds` 和新增的 `images`。历史成功计划仍引用的截图不会被清理。
- **规划**：`RunBatchPlan` 同步认领当前输入修订，后台只提交新增或修改过的素材。无变化时返回现有运行。排队期间输入修订号变了，旧运行标记为 `superseded`。某个输入版本的后续请求返回同一个 `runId` 对应的记录，包含失败或取消的终态；新输入版本才会认领新运行。手动与夜间共享认领，夜间每天对同一项目/目标日期最多派发一次。修改输入时，显示 `batch.inputRevision !== batch.currentInputRevision` 的旧计划提示。
- **展示**：`batch.plan` 包含 `projectSummary`、`tasks`、`questions`、`dispositions`。复制队列按 `batch.readyTaskIds` 的顺序渲染；阻塞任务仍位于 `plan.tasks`（`blocked: true`）。已完成状态另由 `task.done` 表示。
- **设置与授权**：首次启用，或切换服务／自定义 Base URL 时，界面须再次确认发送对象，提交 `consentGranted: true, confirmDataTransfer: true`。提问后授权只继续原问题，定向调整后授权只继续原调整。新安装默认选中今日和夜间规划，授权前均不执行。夜间默认本地 23:00。
- **连接**：`direct`（Codex 登录）、`magpie`（本机 GPT 网关）和 `custom`（API + Codex）使用本机 Codex。API 直连（`api`）由 Mornstack 直接连接服务。两种自定义 API 方式都填写 `baseUrl`、`model`，按需提供 `apiKey`；服务需支持 Responses、工具调用、结构化输出，有截图时还需支持图片输入。密钥按服务地址保存在本机凭据库，读取设置只返回 `hasApiKey`。Magpie 密钥由 `Options.MagpieKey` 或 `MORNSTACK_MAGPIE_KEY` 提供。
- **代理**：`proxyMode` 支持 `off | auto | manual`。自动识别环境或系统中已启用的回环代理；手动用 `proxyUrl` 指定 HTTP、HTTPS 或 SOCKS5 地址与端口。Magpie 始终直连本机。应用不改系统代理或共享 Codex 配置。
- **检测**：设置页用 `CheckConnection(ctx, id, SettingsInput)` 测试未保存的配置，超时 30 秒。Codex 方式发送固定结构化问题；API 直连请求模型读取合成文件并返回其中的标记。检测不发送用户项目数据；`CancelConnectionCheck(id)` 可停止。完整读代码＋两图验收由 `TestPlannerConnection(ctx)` 提供。
- **文件读取**：API 直连的画像、规划和问答仅能访问本次选定目录的有界文件索引、搜索和文本读取工具；归类不提供工具。工具结果和上下文随本次运行释放。
- **上下文**：规划只送新增或改过的素材、现有任务摘要和项目索引。问答只送所选任务、本版问答和未完成依赖邻域；历史折叠记录不进模型。两类请求的序列化数据上限均为 192 KiB，截图不超过 24 张、合计 40 MiB；超限明确报错。它们是应用输入预算，不是模型的 token 窗口。API + Codex 可设 `contextWindow`（token），留空使用模型默认，并由 Codex 负责运行中的压缩。API 直连限制工具次数和证据大小，不发独立压缩请求。

## 事件

| Topic | Payload |
|---|---|
| `plan:progress` | `Progress`：`runId, projectId, targetDate, stage, elapsedMs, usage` |
| `plan:completed` | `Completion`：`{ run, batch }`；批次已提交，可重新查询 |
| `plan:failed` | `PlanRun`：`state` 为 `failed` / `canceled` / `superseded`，`error` 给出归类；保留原计划 |
| `login:status` | `LoginStatus`：`starting` / `waitingForBrowser` / `signedIn` / `failed`；有 `url` 时可引导打开浏览器 |

事件与 binding 返回值是同一套 camelCase 数据结构。终态可能比 React 收到启动结果更早，页面应先订阅再启动，恢复页面时查询 ListActiveRuns 与当前计划，展开历史时再按项目读取最近运行。

## 验收

```sh
go test ./...
```

默认合成批次覆盖合并、拆分、任务依赖、阻塞问题及两张截图。macOS 测试会用本地模拟 Responses 服务实跑已安装的 Codex，检查实际权限和附件，不消耗模型额度。真正的服务验收需要以下环境变量，且会消耗所选服务额度：

```sh
# 直连：先用应用登录方法为专用 Codex Home 完成登录
MORNSTACK_REAL_CODEX_TEST=direct \
MORNSTACK_REAL_CODEX_HOME="$HOME/Library/Application Support/Mornstack/codex-home" \
go test ./internal/planner -run '^TestRealCodexAcceptance$' -v

# Magpie：使用 /v1/models 返回的精确 GPT ID
MORNSTACK_REAL_CODEX_TEST=magpie MORNSTACK_REAL_MAGPIE_MODEL='<GPT ID>' \
go test ./internal/planner -run '^TestRealCodexAcceptance$' -v
```

`MORNSTACK_REAL_CODEX_TEST=1` 同时跑两种连接；可以用 `MORNSTACK_REAL_CODEX_BIN` 指定待验收的 Codex CLI。验收前别把共享 `~/.codex` 指定为测试的 Codex Home。

## 源码地图

- `internal/model/{model,date,routing}.go`：领域类型、错误码和采集日期。
- `internal/store/{store,capture,plans,migrate,profiles,routing}.go`：SQLite、采集事务、批次认领和计划发布。
- `internal/media/media.go`：图片校验、去重、读取和清理。
- `internal/planner/{discover,profile,prompt,schema,validate,runner,probe,models,routing,routing_probe,process_unix,process_other}.go`：探测、权限、规划与 Codex 进程。
- `internal/scheduler/scheduler.go`：本地定时与唤醒补跑。
- `internal/service/{service,capture,plans,settings,profiles,inbox,work,lock_unix,lock_other}.go`：门面、事件和生命周期。各包的 `*_test.go` 包含其验收与回归测试。

## v0.2：统一收件箱、画像和晨间计划栈

先存图文，再分诊。`AddTodo` 的 `projectId` 可传 `""`，返回已持久化的 `unassigned`；有项目时直接返回 `manual`。适配层无需等待 Codex。为避免极快分诊的终态早于 AddTodo 的 Promise，先订阅 `todo:routed`，再提交；按 `todoId` 对账或重查，不要用较早的采集响应覆盖已收到的终态。

| 工作流 | 新增 Facade |
|---|---|
| 项目画像 | `GetProjectProfile(projectId)` · `RefreshProjectProfile(ctx, projectId)` · `UpdateProjectHints(projectId, ProjectHintsInput)` → `ProjectProfile` |
| 收件箱 | `ListTodosByDate(targetDate, projectId)` · `ListNeedsConfirmationTodos()` → `[]TodoItem` |
| 分诊纠偏 | `AssignTodoProject(todoId, projectId, addAliasHint)` · `RetryRouteTodo(todoId)` → `TodoItem` |
| 晨间计划 | `ListBatchesByDate(targetDate)` → `[]Batch` · `DeferTaskToDate(taskId, MoveTodoInput)` → `TodoItem` |

- **全局视图**：`ListTodosByDate(date, "")` 合并全部项目与未归属待办。`ListNeedsConfirmationTodos` 跨日期返回 `needs_confirmation` 和 `unassigned`，不含正在分诊的记录。晨间计划返回该日期所有项目各自最新的成功批次，继续用 `currentInputRevision` 标注过期。
- **画像**：`ProjectProfile` 包含 `status`（`pending | profiling | ready | failed`）、`summary`、`techStack`、`modules`（`name, area, keywords`）、`uiKeywords`、`aliases`、`notes`、`profiledAt` 和 `error`。新项目或项目目录变化会排队；未授权时保持 `pending`。刷新失败保留上次成功内容和时间，待办规划只将 `ready` 画像当作探索索引。编辑提示传 `{aliases, notes}`，是完整覆盖；人工改归时的 `addAliasHint` 则追加去重。
- **分诊**：`TodoItem.assignmentStatus` 为 `manual | unassigned | routing | auto_assigned | needs_confirmation`；`routeCandidates` 最多三项，每项 `{projectId, projectName, confidence, reason}`，另有 `routeReason`。零项目提示添加项目；单项目或文本唯一命中项目名／别名时本地归入，置信度为 1。只有多项目且本地无法唯一确认时才用轻量模型，需开启分诊并授权，达到 0.78 且目标有效才自动归入。连接不可用、目录超出分诊预算或结果不确定时留在收件箱。重试自动归属项会先退回收件箱；人工归属项通过改归接口纠偏。
- **自动规划**：新安装默认选中今日和夜间开关，获得数据授权后才执行；既有设置保持用户选择。今日已归属项目的新增、首次确认归属或移入，共用该项目的 **45 秒**防抖（`auto_today`）。编辑旧素材不启动或顺延计时，但下次规划会包含其改动；删除或移走最后一条计时素材即撤销倒计时。打开应用或开关设置不为旧素材创建计时。删除不启动规划，删除已规划素材也不标记旧计划为过期。明日素材只在夜间时段批量规划，或由用户显式提前触发。
- **顺延**：桌面使用 `DeferTaskToPlan(taskId, MoveTodoInput)` 在两日计划栈直接移动未完成的依赖链，保留 Prompt、澄清内容与截图引用。操作不生成素材、不启动模型。

| Topic | Payload |
|---|---|
| `project:profile` | `{ projectId, profile }`，包含排队、执行、完成或失败状态；提示修改也发同一事件 |
| `todo:routed` | 完整 `TodoItem`，用于开始分诊、分诊终态和人工归属更新 |

新增执行入口仍在 Go Service 内；`app.go` 已有的事件桥接可直接转发这两个 topic。新增方法的 Wails binding 由桌面协作者转接。后台只有一个 Codex 执行槽，按 **分诊 → 手动／今日规划 → 画像 → 夜间规划** 选取下一项；不抢占已运行任务。未执行的收件箱和画像只以状态记录留在 SQLite，计划队列不预载待办正文或图片。

### v0.2 验收

`go test -race ./...` 覆盖 v0.1 实际 SQLite 文件迁移、低内存 Pragma、合成画像与图片分诊、手动改归与旧结果竞态、四档优先级、今日三条合并触发、以及顺延后的截图引用。默认测试不会发起真实模型请求。

### 已发布计划的本地操作

- 已发布的任务、完成态与澄清由 SQLite 中的当前计划持有。增量规划只把现有未完成任务作为依赖与明确补充的上下文，不重发它们的原素材和截图。发布与素材版本确认在同一事务提交。
- `AnswerQuestion` 直接写入关联任务的 Prompt、更新截图并重算阻塞；没有任务的澄清也只保存本地，直到用户显式生成。仅显式勾选「记为项目约定」的内容跨版本保留，在下一次规划时顺带整理。
- `ReplanBatch(ctx, projectId, date, true)` 是按最新代码刷新未完成任务的明确入口；完成和删除的任务不进入刷新范围。
- **提问**：`AskTaskQuestion(ctx, AskTaskInput)` 只读代码、返回答案与依据，不改 Prompt、依赖或完成状态。多选时问答记在第一个所选任务；`TaskQA.suggestedAdjustment` 只用于填入编辑框。
- **定向重新生成**：`AdjustTasks(ctx, AddTodoInput{TargetTaskIDs: ...})` 按填写的调整要求生成新版。完整替换选中任务，仅允许更新确实受影响的未完成关联任务。旧回答及其补图只保留在未替换任务；同名新问题按新 ID 等待确认。旧讨论标记 `archived: true` 供折叠查看，不参与新版问答。生成失败、取消，或生成中目标的澄清被编辑，都保留已发布的任务。

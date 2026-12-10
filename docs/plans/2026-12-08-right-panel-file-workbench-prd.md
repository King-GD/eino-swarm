# PRD：右侧工作台多 Tab 文件预览（方案 B · Phase 1）

- **日期**：2026-12-08
- **分支**：`feature/right-panel-file-workbench`
- **状态**：Implemented（Phase 1 已落地实现）

---

## 1. 背景与问题陈述

当前 zwai 桌面端与 Web 端中，用户从右侧栏文件树（`FilesTab`）或对话消息里的文件路径链接（`WorkspaceFileLink`）打开文件时，统一通过 `WorkspaceFilePreview` 弹出居中模态框 `FilePreviewDialog`（基于 `WidePreviewDialog`，`h-[85dvh] max-w-5xl`）。

这套纯弹窗方案在 AI Agent 协作场景下存在 3 个核心体验痛点：
1. **阻断对话工作流**：模态框带遮罩覆盖主对话流与底部输入框（Composer），用户无法「边看生成文件/代码，边在对话框继续追问或下达修改指令」。
2. **多文件浏览与对照成本高**：每次查看下一个文件都必须「点开 → 查看 → Esc 关闭 → 再点下一个」，无法在多个文件之间快速切换对照。
3. **缺少与对话的闭环联动**：在文件预览内看到某段内容想让 Agent 改，无法一键把当前文件路径引用回输入框。

---

## 2. 行业调研与方案选型

### 2.1 参考实现对比
- **DeepSeek Harness（`dsh` + `DSH-better-sidebar`）**：
  - 将右侧栏升级为 VS Code 风格工作台，支持多文件 Tab 栏（横向滚轮滚动）、目录树与预览并排、富格式预览（Markdown/Mermaid/HTML/Office/图片/音视频），小屏自动降级为抽屉。
- **OpenAI Codex Desktop App**：
  - 采用非阻塞分屏（左会话、中对话、右工作区/Diff），允许边看变更边沟通。
  - **需规避的教训**：早期版本将文件预览硬塞进固定窄侧栏，导致代码严重折行、三栏拥挤；打开特定文件时侧栏强行撑宽破坏用户手动布局。

### 2.2 布局方案对比与选型结论
| 方案 | 结构 | 优缺点 | 结论 |
| :--- | :--- | :--- | :--- |
| 方案 A：主区独立分屏 | `左栏 \| 对话 \| 文件工作台 \| 右栏` | 4 列在 14 寸屏易挤爆，需要复杂的多栏联动折叠 | 不作为 Phase 1 首选 |
| **方案 B：右栏升级为统一工作台** | `左栏 \| 对话 \| 右栏工作台（文件树 / 多文件 Tab / 代理 / 追踪 / 记忆）` | 始终保持三栏不拥挤；天然复用现有 `RightPanel`、`ResizeHandle` 与 Inspector Tab 体系；配合自动扩宽与按需目录树分屏可避开 Codex 窄栏折行问题 | **Phase 1 采用方案 B** |

---

## 3. 目标与非目标

### 3.1 Phase 1 目标（本次范围）
1. **非阻塞右侧文件工作台**：在宽屏（`>= 1120px`，与右侧栏分栏停靠断点对齐）下，点击文件树或对话文件链接后，在右侧 `RightPanel` 的「文件」Tab 内打开预览，不再遮挡主对话流与 Composer。
2. **VS Code 式多文件 Tab 管理**：支持临时预览标签（Preview Tab，斜体）与固定常驻标签（Pinned Tab），支持多文件切换、中键/按钮关闭、滚轮横向滚动。
3. **可切换的分屏目录树**：文件打开后，用户可通过按钮随时展开/收起左侧目录树，宽屏下支持自动并排。
4. **智能宽度管理与记忆**：放宽右栏最大宽度上限，打开文件时自动平滑扩宽至可读宽度，拖拽后持久化到 `localStorage`，全部关闭后恢复紧凑宽度。
5. **保留全屏弹层兜底**：工具栏提供「全屏展开」按钮，宽表格（CSV/XLSX）、大图、HTML 成品可一键切回原有 `WidePreviewDialog` 大视野查看。
6. **对话闭环联动**：预览工具栏提供「引用 `@path`」快捷按钮，一键把相对路径填入 Composer。
7. **端兼容与无回归**：原生手机 App（`mobile/`）保持现有全屏二级页推送不变；Web 窄屏（`< 1120px`）自动降级为单栏全屏覆盖/弹层；现有文件预览与 E2E 用例保持兼容。

### 3.2 非目标（留待 Phase 2 及以后）
- **在线代码编辑与防冲突保存**（CodeMirror 6 + 后端乐观锁写接口）→ Phase 2。
- **内置 Git 客户端 / 终端面板重组** → 不在本次范围。
- **插件化 Viewer Registry 重构与 Diff Review 接入工作台** → Phase 2。
- **原生 iOS / Android 端（`mobile/`）交互改造** → 不在本次范围。

---

## 4. 详细交互与功能规格

### 4.1 桌面端（视口宽度 `>= 1120px`）

#### A. 打开文件的两种入口
1. **右侧栏文件树（`FilesTab`）**：
   - **单击文件行** / 键盘 `Enter`：以 **临时预览标签（`pinned: false`）** 打开；若已存在未固定标签，则复用替换该标签位置，避免连点多个文件撑爆标签栏。
   - **双击文件行**：直接以 **固定标签（`pinned: true`）** 打开（若该文件已作为临时标签打开，则就地升级为固定标签）。
   - **当前激活文件高亮**：文件树中同步高亮工作台当前激活的文件行。
2. **对话消息中的文件路径（`WorkspaceFileLink`）**：
   - 单击链接时，若匹配到唯一文件：自动关闭互斥的 `SideChat`（如有）、展开右侧面板并切到「文件」Tab、以临时预览标签打开该文件。
   - 若匹配到多个同名路径：沿用现有 `WorkspaceFileChoices` 选择弹窗，用户选定具体路径后进入右侧工作台打开。

#### B. 多 Tab 标签栏（`WorkbenchTabStrip`）
- **视觉区分**：
  - 临时预览标签（`pinned: false`）：文件名显示为*斜体*，悬停或激活时显示图钉按钮（`Pin`）。
  - 固定常驻标签（`pinned: true`）：文件名显示为正体。
- **固定触发方式（3 种）**：
  1. 文件树双击文件；
  2. 点击标签上的图钉按钮；
  3. 双击标签标题。
- **关闭行为**：
  - 点击标签 `×` 或鼠标中键点击标签关闭；
  - 关闭当前激活标签时，自动激活相邻标签；
  - 关闭最后一个标签后，退出预览态并回到完整 `FilesTab` 文件树视图。
- **溢出滚动**：
  - 标签超出宽度时支持横向滚动，且在标签栏上滚动鼠标滚轮（`deltaY`）自动转为横向滚动（`scrollLeft`）。
- **Inspector 顶部「文件」Tab 计数徽标**：
  - 当有打开的文件标签时，在 `RightPanel` 顶部的「文件」Tab 旁显示已打开文件数量徽标；切去「代理 / 追踪 / 记忆」再切回「文件」时，已开标签与当前激活项完整保留。

#### C. 分屏目录树触发规则
- 标签栏最左侧提供 **`目录`（Tree Toggle）** 按钮：
  - **未打开任何文件时**：直接展示完整的 `FilesTab` 文件树，不显示标签栏。
  - **已打开至少 1 个文件时**：
    - 手动点击 `目录` 按钮：在预览区左侧展开/收起宽度 `196px` 的紧凑目录树，形成「左树 + 右预览」并排分屏；
    - **纯派生几何约束**：是否显示分屏目录树由 `panelWidth >= 520px && treeOpen` 纯派生计算；当右栏宽度 `< 520px` 时自动隐藏分屏目录树以保证预览正文宽度。

#### D. 预览工具栏与渲染区（`FilePreviewPane`）
完整复用现有 `FilePreviewDialog` 的所有渲染能力（代码语法高亮、Markdown 渲染、HTML 沙箱 iframe、CSV/TSV 表格、Office/EPUB 文档包、图片缩放、音视频播放、大文件/不支持类型提示与下载），顶部工具栏包含：
1. **文件路径面包屑**：单行截断，hover `title` 显示完整相对路径。
2. **模式切换**（Markdown / HTML / CSV / TSV）：`预览` / `源码`。
3. **操作按钮组**：
   - **引用 `@path`**：将路径插入当前主对话的输入框并聚焦。任务文件使用相对路径，项目文件使用打开时选定的目录、保留有意义的空白。右侧文件保持打开。
   - **复制内容**（文本文件可用）。
   - **刷新**（重新拉取文件内容）。
   - **在文件管理器中显示**（`canReveal` 为 true 时显示）。
   - **全屏展开（Expand）**：弹出原有 `WidePreviewDialog` 模态框展示当前文件；按 `Esc` 或点击关闭后退回工作台，不关闭对应 Tab。
   - **下载**。

#### E. 右栏宽度管理与拖拽策略
- **拖拽范围**：将 `RightPanel` 的 `ResizeHandle` 范围从当前的 `260–640px` 放宽为：
  - 最小宽度：`280px`
  - 停靠时最大宽度：`min(960px, floor(viewportWidth * 0.65), viewportWidth - sidebarWidth - 360px)`，为中间对话区保留至少 `360px`。
- **自动扩宽与恢复**：
  - 记住用户手动拖拽的常规宽度（持久化至 `localStorage`，默认 `352px`）。
  - 首次从「未开文件」进入「文件预览态」时，若当前宽度 `< 540px`，自动扩宽至 `min(620px, maxWidth)`。用户调整过预览宽度时，在当前可用范围内恢复其设置。
  - 关闭全部文件标签回到纯文件树态时，若未手动固定宽栏，平滑恢复至常规宽度。

#### F. 键盘与焦点边界
- **文件树连续浏览**：在分屏目录树中用 `↑ / ↓ / Enter` 打开预览时，**不强行抢走文件树焦点**，方便键盘连续扫文件。
- **文件标签切换**：焦点在文件标签上时，`← / →` 同时移动焦点和选中项。
- **关闭标签快捷键**：焦点在工作台内时，`⌘W`／`Ctrl+W` 关闭选中文件。被关闭的文件若持有焦点，焦点移到接替选中的文件标签。最后一项关闭时返回目录树。
- **全屏弹层快捷键**：在全屏展开态下，`Esc` 仅关闭全屏弹层、将焦点归还工作台内嵌控件，不销毁已打开的 Tab。

---

### 4.2 手机端与窄屏适配

| 运行环境 | 表现规则 |
| :--- | :--- |
| **原生手机 App（`mobile/`，Capacitor iOS/Android）** | **保持现有实现不变**。继续使用 [mobile/src/components/file-browser.tsx](../../mobile/src/components/file-browser.tsx) 的全屏二级页推送（文件列表 → 详情预览 → 返回键退出），不引入桌面工作台分屏。 |
| **Web 端手机 / 极窄窗口（`frontend/`，`< 1120px`）** | 点击文件打开独立全屏弹层预览，不写入工作台标签；宽屏查看内嵌预览时缩窄窗口会将该可见文件保活到弹层，后台文件标签保持隐藏。 |

---

## 5. 技术架构与影响模块

### 5.1 新增与改造模块清单（均位于 `frontend/src/`）
1. **新增 `store/workspace-workbench.ts`**
   - 按 `threadId` 隔离管理 `tabs: WorkbenchFileTab[]`、`activeTabId`、`treeOpen`（用户目录树开关偏好）、`expanded` 与 `lastDeleted`（文件删除通知），每个 `WorkbenchFileTab` 独立携带冻结的 `citeRoot`（不污染后端 API 查询参数类型 `FileLocation`）。
   - 提供 `syncThread`、`openFile(threadId, path, { location, citeRoot, pin })`、`selectTab`、`pinTab`、`closeTab`、`closeDeletedPath`、`closeOtherTabs`、`closeAll`、`setTreeOpen`、`toggleTree`、`setExpanded`。
2. **新增 `lib/panel-width.ts`**
   - 参考 `lib/sidebar-width.ts` 实现右栏常规宽度与工作台宽度的 `localStorage` 读写，停靠时由 `panelMaxWidth(viewportWidth, sidebarWidth)` 根据实际左栏宽度计算上限，并由 `resolveSplitTreeVisible(panelWidth, treeOpen)` 纯派生计算分屏目录树是否可显示（`>= 520px`）。
3. **拆分 `components/app/file-preview.tsx`**
   - 抽离纯内容组件 `FilePreviewPane`（工具栏 + 渲染区，支持 `citeRoot`、`onExpand`、`onCite`、`showPathBar`、`testId`）。
   - `FilePreviewDialog` 退化为 `WidePreviewDialog` + `DialogHeader` + `FilePreviewPane` 的薄封装，保证原有调用方与单测 100% 兼容。
4. **新增 `components/app/file-workbench.tsx`**
   - 承载多 Tab 标签条（含横向滚轮、同名标签范围/目录消歧、图钉、中键关闭）、`目录` 切换按钮、分屏目录树与 `FilePreviewPane` 的组合布局，统一接管标签关闭与固定时的工作台内部焦点保持。
   - 控制文件行数严格低于 1000 行（遵循仓库单文件行数上限规范）。
5. **改造 `components/app/workspace-file-preview.tsx`**
   - `App.tsx` 提供工作台的视口模式、实际可见状态和打开回调：宽屏（`>= 1120px`）写入 `useWorkspaceWorkbench` 并在右侧内嵌展示；窄屏（`< 1120px`）使用独立的模态弹层预览而不污染工作台标签（宽屏正在阅读的内嵌预览在缩窄窗口时自动保活到弹层，后台标签与 Scheduled / Settings 遮挡态不误触发弹层）。
   - 全屏或窄屏弹层内点击「引用 `@path`」自动退出阻塞弹层并将焦点交给输入框。
6. **改造 `components/app/files-tab.tsx`**
   - 区分 `onClick`（`pin: false`）与 `onDoubleClick`（`pin: true`）；支持传入 `activePath` 高亮当前工作台正在查看的文件；支持紧凑模式（用于分屏窄目录树）。
7. **改造 `components/app/panel.tsx`、`app-panel.tsx` 与 `App.tsx`**
   - `RightPanel` 接入 `panel-width.ts` 的持久化与动态 `max` 宽度，在「文件」Tab 中常驻挂载 `FileWorkbench` 并持久包裹 `FilesTab`（仅按打开标签与派生 `showSplitTree` 切换工作台内部布局）。
   - `App.tsx` 将 Composer 引用插入回调与 `showInspector("files")` 接入 `WorkspaceFilePreview`，复用 `showInspector` 既有的「关闭 `SideChat` + 展开右栏 + 切到目标 Tab」逻辑。
8. **国际化文案 `lib/messages-en.ts`、`lib/messages-zh.ts`**
   - 补齐标签固定、关闭、关闭其他、展开目录树、全屏预览、引用到输入框等中英文文案。

### 5.2 关键边界条件与兼容性约束
- **`data-testid="file-preview"` 唯一性**：同一时刻 DOM 中只存在一个 `data-testid="file-preview"`（普通态挂在 `FilePreviewPane` 上，点击全屏展开时转移到 `WidePreviewDialog` 上），确保 `frontend/e2e/file-preview.spec.ts`、`mermaid.spec.ts`、`task-workspace.spec.ts`、`conversation.spec.ts` 等现有 E2E 选择器语义一致。
- **切换会话（`threadId` 变化）**：立即清空或隔离原会话的打开标签与全屏态，防止跨会话串显旧文件（与现有 `workspace-file-preview.test.tsx` 的会话切换关闭断言一致）。
- **`fileScope`（任务文件 vs 项目目录）**：每个 Tab 的唯一 ID 包含 `threadId + location.scope + (location.root || citeRoot || "") + path`，避免同名文件在任务目录、不同项目根目录及缺少 `location.root` 的目录列表间混淆；注意 `AppPanel` 中切走「文件」Tab 时 `useEffect` 重置 `fileScope` 的逻辑不会破坏已打开项目文件 Tab 的 `location` 与冻结的 `citeRoot`。
- **`SideChat` 互斥关系**：复用 `App.tsx` 中 `showInspector("files")` 现有行为——从对话点文件链接时关闭 `SideChat` 并展示右栏工作台；用户手动打开 `SideChat` 时隐藏右栏但不清空工作台已开标签。
- **安全与路径原则**：工作区仍是锚点而非沙箱（不引入误导性文案）；所有 HTTP 文件读取/下载/搜索继续走既有后端校验与路径穿越防护。

---

## 6. 验收标准（Acceptance Criteria）

### 6.1 功能验收
- [ ] 在桌面宽屏（`>= 1120px`）单击侧边栏文件或对话中的文件链接，文件在右侧「文件」工作台内立即打开，主对话流与底部输入框始终可滚动、可输入、可发送。
- [ ] 单击多个文件时复用唯一斜体临时标签；双击文件树、点图钉或双击标签后固定为常驻标签，再单击新文件新增标签，可多 Tab 自由切换与关闭。
- [ ] 点击 `目录` 按钮可在右侧工作台内展开/收起分屏目录树；宽栏拖拽超出阈值可平滑并排浏览。
- [ ] 预览工具栏的「预览/源码切换、复制、刷新、在文件管理器中显示、下载、引用 `@path`、全屏展开」全部可用；全屏展开按 `Esc` 退回工作台且不丢失 Tab。
- [ ] 右栏可左边缘拖拽至宽阅读尺寸并持久化，关闭全部标签后自动恢复紧凑宽度。
- [ ] 切换会话（`threadId` 变更）后，上一会话打开的标签与全屏状态自动清空，无竞态残留。
- [ ] 视口宽度 `< 1120px` 时打开独立全屏弹层预览。原生手机端 `mobile/` 保留现有导航。

### 6.2 自动化测试验收
- [ ] 新增单元测试：`workspace-workbench.test.ts`（Tab 生命周期、单/双击、Pin/Close、会话隔离）、`panel-width.test.ts`（夹紧与持久化）、`file-workbench.test.tsx`（多 Tab、目录树分屏、引用与全屏切换）。
- [ ] 回归既有前端单测：`file-preview.test.tsx`、`workspace-file-preview.test.tsx`、`files-tab.test.tsx` 及全量 `frontend` TypeScript 类型检查与 Vitest 通过。
- [ ] 回归相关 Playwright E2E：`file-preview.spec.ts`、`mermaid.spec.ts`、`task-workspace.spec.ts`、`conversation.spec.ts` 通过，并补充至少 1 条多 Tab + 边看边聊 E2E 场景。
- [ ] 文档同步更新：`docs/USAGE.md` / `docs/FEATURES.md` 同步反映右侧工作台文件预览能力。

---

## 7. 后续演进路线（Phase 2 预留）
1. **CodeMirror 6 在线编辑**：在 `FilePreviewPane` 的源码模式升级为编辑器，后端提供带文件版本/哈希乐观锁校验的保存接口，支持 `Cmd/Ctrl+S` 保存与未保存状态提醒，避免覆盖后台 Agent 写入。
2. **Viewer Registry 插件化**：参考 `inspector-panels.tsx`，将文件渲染分发抽象为按扩展名/MIME 匹配的 Viewer 注册表。
3. **Diff Review 复用**：将 Agent 的文件修改 Diff 接入同一多 Tab 工作台，支持在右侧分屏中直接审查变更。

# FOFA One 组件使用指南

[桌面与 Web](#web) · [独立手机](#mobile) · [两端代码块](#codeblock) · [交付前走查](#review)

先看任务。跳转地址用链接，立即执行用按钮，保存一个选项用选择控件，切换同页内容用页签。需要输入的操作才展开编辑区。错误能在字段旁解决，就把原因和恢复动作留在那里。

| 需求 | 桌面与 Web | 独立手机 |
| --- | --- | --- |
| 执行动作、图标操作 | [Button 与 CopyButton](#actions) | [Button](#phone-actions) |
| 编辑、校验、切换 | [Label、Input、Textarea、Switch](#forms) · [设置行](#settings) | [Input、Textarea、原生标签](#phone-fields) |
| 选择、导航、查找 | [Select](#select) · [Tabs 与 Disclosure](#navigation) · [Command](#command) | [ChoiceRail 与原生选择](#phone-choice) |
| 确认、菜单、轻量浮层 | [Dialog](#dialog) · [DropdownMenu](#menu) · [Popover 与 Tooltip](#hints) | [业务面板与菜单](#phone-layers) |
| 结果、等待、布局 | [Badge、Skeleton、错误通知](#feedback) · [滚动、分隔、Portal 主题](#layout) | [就地反馈与系统主题](#mobile) |
| 回答和源码 | [MemoMarkdown](#answers) · [CodeBlock](#codeblock) | [PhoneMarkdown](#phone-answers) · [CodeBlock](#codeblock) |

### 复用顺序

1. 查本端 `components/ui` 的导出和同场景调用。每段 TSX 可单独放进对应包的 `src`，`@/` 指向该包的 `src/`。示例用短中文展示意图，接入时沿用本端翻译和业务回调。
2. 先用默认值与现有 `variant`、`size`。再用业务组件组合标题、权限、状态和操作。请求、线程归属、重试及防重留在业务层，公共原语只负责交互语义、样式和可组合接口。
3. 同一用途确有可复用的差异，在原语里增加有明确语义的有限变体，检查原默认值和所有使用方。仅当语义或交互模型不同且无法组合时新增原语。同步更新这里的导入、参数、正反例和真实调用链接。
4. 颜色、字号、圆角和焦点沿用本端语义变量。容器处理宽度、换行和排列。不要用固定色、任意半径或局部 `ring-0` 覆盖按钮状态。文件选择、原生日期、范围、平台选择器等需保留浏览器或系统能力时用相应原生控件，仍提供标签、错误提示和键盘入口。不要用可点击的 `div` 模仿按钮或开关。

## Web

Wails 和浏览器共用 [frontend 原语](../frontend/src/components/ui)。窄屏 Web 仍使用 Web 组件。主题见 [基础样式](../frontend/src/index.css) 和 [品牌配色](../frontend/src/styles/palettes.css)。FOFA One（`zwai`）与 FOFA（`fofa`）分别核对浅色、深色和跟随系统的切换。

### Actions

[Button](../frontend/src/components/ui/button.tsx) 接受原生按钮参数及 `asChild`。表单内普通操作写 `type="button"`，只有提交才用 `submit`。`default` 给主动作，`outline` 给取消，`secondary` 给次要实心动作，`ghost` 给工具栏，`destructive` 给明确破坏性动作，`link` 给链接外观。跳转要让 `asChild` 的单个子链接保留 `href`，不要嵌套两个可点击元素。

`size` 有 `default`、`sm`、`lg`、`icon`、`icon-sm`、`icon-xs`、`icon-2xs`。图标按钮要有动作名称，装饰图标隐藏。图标档默认命中区至少 24×24 CSS px，最小档保留 `size-5` 的尺寸类和小图形，不要仅凭图标大小判断热区。[登录](../frontend/src/components/app/account-sign-in.tsx)和[失败重试](../frontend/src/components/app/agent-failure.tsx)展示业务调用。

```tsx
import { RotateCw } from "lucide-react"
import { Button, type ButtonProps } from "@/components/ui/button"

export function Retry({ busy, retry }: { busy: boolean, retry: () => void }) {
  const appearance: ButtonProps = { variant: "ghost", size: "icon" }
  return <Button {...appearance} type="button" aria-label="重试" aria-busy={busy}
    disabled={busy} onClick={retry}><RotateCw aria-hidden /></Button>
}

export function HelpLink({ href }: { href: string }) {
  return <Button variant="link" asChild><a href={href}>查看帮助</a></Button>
}
```

[CopyButton](../frontend/src/components/app/copy-button.tsx) 适合复制回答等已有原文。传 `text`，当界面没有可选原文时加 `showTextOnFailure`，已有原文时避免重复展示。可给 `label`、`aria-label` 和 `icon-sm | icon-xs | icon-2xs`。只在写入成功后确认，拒绝时保留可选原文与重试入口。检查宿主权限，勿把复制事件触发当成写入成功。调用见[用户消息](../frontend/src/components/app/transcript-user-message.tsx)。

```tsx
import { CopyButton } from "@/components/app/copy-button"

export function CopyAnswer({ text }: { text: string }) {
  return <div><p className="whitespace-pre-wrap break-words select-text">{text}</p><CopyButton text={text} aria-label="复制回答" /></div>
}
```

### Forms

| 组件与调用 | 使用方式 | 避免 |
| --- | --- | --- |
| [Label](../frontend/src/components/ui/label.tsx) · [项目表单](../frontend/src/components/app/project-dialog.tsx) | `htmlFor` 指向唯一 `id`，可点击名称聚焦 | 仅用占位符命名 |
| [Input](../frontend/src/components/ui/input.tsx) · [分享设置](../frontend/src/components/app/conversation-share.tsx) | 与 Textarea 共用 `fieldClassName`（仅供原语内部复用），单行值，原生 `type`、`value`、`onChange`、`readOnly` | 用禁用态代替可选取的只读值 |
| [Textarea](../frontend/src/components/ui/textarea.tsx) · [主输入](../frontend/src/components/app/composer.tsx) | 多行文本，`rows`、`value`、`onChange`，高度和发送快捷键由调用方管理 | 输入法组词时拦截 Enter，或清掉失败草稿 |
| [Switch](../frontend/src/components/ui/switch.tsx) · [记忆设置](../frontend/src/components/app/memory-settings.tsx) | 即时二元偏好，`checked`、`onCheckedChange`、`disabled`，尺寸 `default` 或 `sm` | 多选列表或等待整表确认的勾选 |

```tsx
import { useId, useState } from "react"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { Switch } from "@/components/ui/switch"

export function Details() {
  const id = useId()
  const [name, setName] = useState("")
  const [preview, setPreview] = useState(false)
  const invalid = name.length > 0 && !name.trim()
  return <>
    <Label htmlFor={id}>名称</Label>
    <Input id={id} value={name} onChange={e => setName(e.target.value)}
      aria-invalid={invalid} aria-describedby={invalid ? id + "-error" : undefined} />
    {invalid && <p id={id + "-error"} role="alert">名称不能全是空格</p>}
    <Label htmlFor={id + "-notes"}>备注</Label>
    <Textarea id={id + "-notes"} rows={3} />
    <Switch id={id + "-preview"} checked={preview} onCheckedChange={setPreview} />
    <Label htmlFor={id + "-preview"}>显示预览</Label>
  </>
}
```

### Settings

设置页用 [settings-field](../frontend/src/components/app/settings-field.tsx) 统一列宽、标签和检索。`SettingsPage` 包住页面，`SettingsSection` 分组，`Field` 给单个接受 `id` 的子控件注入关联。不要传多个并列控件或吞掉 `id` 的外壳。见[模型设置](../frontend/src/components/app/model-settings.tsx)。

```tsx
import { Field, SettingsPage, SettingsSection } from "@/components/app/settings-field"
import { Input } from "@/components/ui/input"

export function ServerSettings({ query }: { query: string }) {
  return <SettingsPage title="连接">
    <SettingsSection title="服务">
      <Field label="服务地址" query={query} wide><Input type="url" /></Field>
    </SettingsSection>
  </SettingsPage>
}
```

复杂行用 `SettingsRow` 的 `label`、`hint`、`htmlFor`，自定义排列只需文案时用 `SettingsCopy`。一个下拉用 `SettingsChoice`，两个并列值用 `SettingsTwinChoice` 的 `left`、`right`，各自提供 `ariaLabel`、`value`、`onValueChange`、`children`。参照[功能模型](../frontend/src/components/app/functional-models.tsx)、[通用设置](../frontend/src/components/app/settings-general.tsx)和[主题卡片](../frontend/src/components/app/theme-cards.tsx)。普通页面不要为样式引入设置页筛选逻辑。

### Select

[Select](../frontend/src/components/ui/select.tsx) 适合单选，按稳定的非空字符串 `value` 匹配。`SelectTrigger` 给可访问名称，`SelectValue` 放占位，`SelectContent` 默认 `position="popper"`。分组才用 `SelectGroup` 和 `SelectLabel`。执行命令用菜单，多选不要伪造拼接值。调用见[辅助模型](../frontend/src/components/app/auxiliary-models.tsx)。

```tsx
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel,
  SelectTrigger, SelectValue } from "@/components/ui/select"

export function Language({ value, choose }: { value: string, choose: (v: string) => void }) {
  return <Select value={value} onValueChange={choose}>
    <SelectTrigger aria-label="语言"><SelectValue placeholder="选择语言" /></SelectTrigger>
    <SelectContent><SelectGroup>
      <SelectLabel>界面语言</SelectLabel>
      <SelectItem value="zh">中文</SelectItem><SelectItem value="en">English</SelectItem>
    </SelectGroup></SelectContent>
  </Select>
}
```

### Navigation

[Tabs](../frontend/src/components/ui/tabs.tsx) 用于同一区域的互斥内容。`TabsList` 命名，`TabsTrigger` 与 `TabsContent` 的 `value` 一一对应。用 `defaultValue` 初始化，外部导航同步时改用 `value` 和 `onValueChange`。不要把删除放成页签。见[文件工作台](../frontend/src/components/app/file-workbench.tsx)。

[Disclosure](../frontend/src/components/ui/collapsible.tsx) 就地展开详情，`summary` 是按钮内容，不能再放按钮。`open` 与 `onOpenChange` 由调用方管理，`failed` 标识失败，摘要同时写清原因。折叠会卸载详情，需保留的输入放在上层。见[客户端记录](../frontend/src/components/app/client-transcript.tsx)。

```tsx
import { useState } from "react"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Disclosure } from "@/components/ui/collapsible"

export function Results() {
  const [open, setOpen] = useState(false)
  return <Tabs defaultValue="result">
    <TabsList aria-label="运行记录">
      <TabsTrigger value="result">结果</TabsTrigger><TabsTrigger value="log">日志</TabsTrigger>
    </TabsList>
    <TabsContent value="result">已完成</TabsContent>
    <TabsContent value="log">
      <Disclosure summary="参数" open={open} onOpenChange={setOpen}>只读模式</Disclosure>
    </TabsContent>
  </Tabs>
}
```

### Command

[Command](../frontend/src/components/ui/command.tsx) 用于可搜索动作或长列表。[模型选择器](../frontend/src/components/app/model-picker.tsx)在现有浮层内用 `Command`。[全局搜索](../frontend/src/components/app/palette.tsx)用 `CommandDialog`，传必填的 `title`，它已包含隐藏标题、对话框和命令根。不要再套一层。自建结果列表用 `shouldFilter={false}` 关闭二次过滤，内置匹配可传 `filter`。请求中区分加载与无结果，清空后恢复候选。

```tsx
import { CommandDialog, CommandEmpty, CommandGroup, CommandInput,
  CommandItem, CommandList } from "@/components/ui/command"

export function Find({ open, setOpen, create }: {
  open: boolean, setOpen: (open: boolean) => void, create: () => void
}) {
  return <CommandDialog title="查找命令" open={open} onOpenChange={setOpen}>
    <CommandInput aria-label="查找命令" placeholder="输入关键词" />
    <CommandList>
      <CommandEmpty>没有匹配项</CommandEmpty>
      <CommandGroup heading="会话">
        <CommandItem value="新建会话" onSelect={() => { setOpen(false); create() }}>
          新建会话
        </CommandItem>
      </CommandGroup>
    </CommandList>
  </CommandDialog>
}
```

已有浮层内只放命令根和列表。用 `label` 命名搜索范围，选择后由宿主决定是否关闭。

```tsx
import { Command, CommandInput, CommandItem, CommandList, CommandEmpty } from "@/components/ui/command"

export function InlineSearch({ select }: { select: (id: string) => void }) {
  return <Command label="选择范围">
    <CommandInput placeholder="查找范围" />
    <CommandList>
      <CommandEmpty>没有匹配项</CommandEmpty>
      <CommandItem value="当前项目" onSelect={() => select("project")}>当前项目</CommandItem>
    </CommandList>
  </Command>
}
```

### Dialog

[Dialog](../frontend/src/components/ui/dialog.tsx) 用于需要独立焦点和明确退出的步骤。`DialogContent` 默认居中，`side="right"` 用于侧面板，`container` 指定挂载点。它已组合 `DialogPortal` 和 `DialogOverlay`，不要重复挂遮罩或用 `overlayClassName` 任意换色。`hideClose` 只在另有可达退出方式时使用。见[删除确认](../frontend/src/components/app/confirm-delete-dialog.tsx)和[定时表单](../frontend/src/components/app/schedule-form-dialog.tsx)。

```tsx
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter,
  DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"

export function ClearFilter({ clear }: { clear: () => void }) {
  return <Dialog>
    <DialogTrigger asChild><Button type="button" variant="outline">重置筛选</Button></DialogTrigger>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>清空筛选条件？</DialogTitle>
        <DialogDescription>所有记录将重新显示。</DialogDescription>
      </DialogHeader>
      <DialogFooter>
        <DialogClose asChild><Button type="button" variant="outline">取消</Button></DialogClose>
        <DialogClose asChild><Button type="button" onClick={clear}>清空</Button></DialogClose>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
```

这里的清空是同步本地动作。异步保存改用受控 `open`、`onOpenChange`，提交按钮不要包 `DialogClose`。等待期间防重，成功后关闭，失败保留值并给出重试。取消时丢弃临时编辑，已保存值保持不变。

### Menu

[DropdownMenu](../frontend/src/components/ui/dropdown-menu.tsx) 收纳次要动作。普通项用 `onSelect`，危险项加 `destructive`，不可用项用 `disabled`。一组互斥项用 `DropdownMenuRadioGroup`，独立开关用 `DropdownMenuCheckboxItem`。长表单改用对话框。见[账户菜单](../frontend/src/components/app/desktop-account-menu.tsx)和[思考等级](../frontend/src/components/app/thinking-picker.tsx)。复选项为导出示例，未找到业务调用。

```tsx
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuTrigger, DropdownMenuContent, DropdownMenuLabel,
  DropdownMenuItem, DropdownMenuSeparator, DropdownMenuRadioGroup,
  DropdownMenuRadioItem, DropdownMenuCheckboxItem } from "@/components/ui/dropdown-menu"

export function ViewMenu({ refresh, sort, choose, pinned, pin }: {
  refresh: () => void, sort: string, choose: (key: string) => void,
  pinned: boolean, pin: (on: boolean) => void
}) {
  return <DropdownMenu>
    <DropdownMenuTrigger asChild><Button type="button" variant="ghost">更多</Button></DropdownMenuTrigger>
    <DropdownMenuContent align="end">
      <DropdownMenuLabel>排序</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={sort} onValueChange={choose}>
        <DropdownMenuRadioItem value="time">时间</DropdownMenuRadioItem>
        <DropdownMenuRadioItem value="name">名称</DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
      <DropdownMenuSeparator />
      <DropdownMenuCheckboxItem checked={pinned} onCheckedChange={v => pin(v === true)}>
        置顶
      </DropdownMenuCheckboxItem>
      <DropdownMenuItem onSelect={refresh}>刷新</DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
}
```

### Hints

[Popover](../frontend/src/components/ui/popover.tsx) 适合就地编辑或补充操作。`PopoverTrigger` 默认提供定位，需独立锚点才用 `PopoverAnchor`。`PopoverContent` 支持 `align`、`sideOffset`、`container`。见[添加菜单](../frontend/src/components/app/composer-add-menu.tsx)和[时间选择](../frontend/src/components/app/schedule-time-picker.tsx)。`PopoverClose` 为显式关闭导出，未找到独立业务调用。

```tsx
import { Button } from "@/components/ui/button"
import { Popover, PopoverAnchor, PopoverTrigger, PopoverContent, PopoverClose } from "@/components/ui/popover"

export function FormatHelp() {
  return <Popover>
    <PopoverAnchor asChild><span>名称列表</span></PopoverAnchor>
    <PopoverTrigger asChild><Button type="button" variant="ghost">格式说明</Button></PopoverTrigger>
    <PopoverContent align="start" aria-label="格式说明">
      每行输入一个名称。
      <PopoverClose asChild><Button type="button">知道了</Button></PopoverClose>
    </PopoverContent>
  </Popover>
}
```

[Tooltip](../frontend/src/components/ui/tooltip.tsx) 只补充简短提示，不能承载必读错误或交互。`TooltipContent` 可选 `default` 或 `bordered`，`sideOffset` 默认 6。应用根已有 `TooltipProvider`，独立示例才自行提供。见[应用根](../frontend/src/App.tsx)和[输入工具栏](../frontend/src/components/app/composer-tools.tsx)。

```tsx
import { Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from "@/components/ui/tooltip"

export function Add({ add }: { add: () => void }) {
  return <TooltipProvider><Tooltip>
    <TooltipTrigger asChild>
      <Button type="button" size="icon" aria-label="添加文件" onClick={add}><Plus aria-hidden /></Button>
    </TooltipTrigger>
    <TooltipContent side="top">从本机选择文件</TooltipContent>
  </Tooltip></TooltipProvider>
}
```

### Feedback

| 角色 | 用法与边界 | 业务入口 |
| --- | --- | --- |
| [Badge](../frontend/src/components/ui/badge.tsx) | 静态状态，`variant` 有 `default`、`outline`、`success`、`warning`、`danger`、`ask`。写出状态文字，不做按钮 | [附件](../frontend/src/components/app/composer-attachments.tsx) |
| [Skeleton](../frontend/src/components/ui/skeleton.tsx) | 通过 `className` 预留内容尺寸。加载时父容器声明忙态，结束后换成内容、空态或错误 | [图表等待](../frontend/src/components/app/chart-pending.tsx) |
| [toastError](../frontend/src/store/toasts.ts) | 跨区域错误用 `message` 和可选 `{id, title}`，同一 `id` 更新现有项。不要在渲染中触发或为普通成功伪造错误 | [App](../frontend/src/App.tsx) 已挂载 [ToastStack](../frontend/src/components/app/toast-stack.tsx) |

```tsx
import { Badge, type BadgeProps } from "@/components/ui/badge"
import { Skeleton } from "@/components/ui/skeleton"
import { toastError } from "@/store/toasts"

export function LoadState({ pending }: { pending: boolean }) {
  const ready: BadgeProps = { variant: "success" }
  return <div role="status" aria-busy={pending}>
    {pending ? <><span className="sr-only">正在加载</span>
      <Skeleton aria-hidden className="h-4 w-full" /></> : <Badge {...ready}>已就绪</Badge>}
  </div>
}

export function reportFailure() {
  toastError("请检查连接后重试", { id: "list:load", title: "列表加载失败" })
}
```

`buttonVariants`、`badgeVariants` 是各自模块内生成类名的函数，只生成外观，不提供键盘、禁用或读屏语义。页面优先直接用组件。

以下写法仅用于原语内部或预览，不要将生成的类名再传回同一个组件。

```tsx
import { buttonVariants } from "@/components/ui/button"
import { badgeVariants } from "@/components/ui/badge"

export const cancelStyle = buttonVariants({ variant: "outline", size: "sm" })
export const pendingStyle = badgeVariants({ variant: "warning" })
```

### Layout

[ScrollArea](../frontend/src/components/ui/scroll-area.tsx) 只给高度受约束、确需独立滚动的区域。`viewportRef` 指向内容视口，根内部已挂 `ScrollBar`（默认纵向），不要让整页出现两条竞争滚动条。[Separator](../frontend/src/components/ui/separator.tsx) 默认水平且 `decorative` 为真。需要辅助技术感知分组时传 `decorative={false}`，不为每行重复划线。两者未找到生产页面直接调用，以下为组合示例。

```tsx
import { useRef } from "react"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Separator } from "@/components/ui/separator"

export function LogList({ rows }: { rows: string[] }) {
  const viewport = useRef<HTMLDivElement>(null)
  return <section aria-label="操作日志">
    <h3>操作日志</h3><Separator />
    <ScrollArea className="h-48" viewportRef={viewport}>
      <ol>{rows.map((row, i) => <li key={i}>{row}</li>)}</ol>
    </ScrollArea>
  </section>
}
```

[SurfaceProvider 与 useSurface](../frontend/src/components/ui/surface.tsx) 传递区域名称，不绘制容器。[设置页](../frontend/src/components/app/settings-dialog.tsx) 用 `settings`。Dialog、DropdownMenu、Popover、Select 的内容层读出名称并写入 `data-surface`。不要假定所有 Portal 都继承祖先 CSS。只在已有区域边界提供上下文。

```tsx
import type { ReactNode } from "react"
import { SurfaceProvider, useSurface } from "@/components/ui/surface"

export function SettingsBoundary({ children }: { children: ReactNode }) {
  return <SurfaceProvider value="settings">{children}</SurfaceProvider>
}

export function PortalBody({ children }: { children: ReactNode }) {
  const surface = useSurface()
  return <div data-surface={surface}>{children}</div>
}
```

### Answers

[MemoMarkdown](../frontend/src/components/app/markdown.tsx) 用于回答，`streaming` 仅在流式阶段开启。不要以渲染后的 DOM 替代原始回答，也不要在页面各自注入 HTML。参照[客户端记录](../frontend/src/components/app/client-transcript.tsx)。

```tsx
import { MemoMarkdown } from "@/components/app/markdown"

export function Answer({ text, pending }: { text: string, pending: boolean }) {
  return <MemoMarkdown text={text} streaming={pending} />
}
```

## Mobile

独立手机包使用[本端原语](../mobile/src/components/ui)和[本端语义变量](../mobile/src/index.css)，[主题监听](../mobile/src/lib/theme.ts)跟随系统明暗。没有 Web 的品牌选择轴。错误留在相关字段或面板内，可用 `role="alert"`，进度用 `role="status"`，避免每次输入重复播报。长内容只在必要区域滚动，检查软键盘、底部安全区和横向溢出。

### Phone actions

[手机 Button](../mobile/src/components/ui/button.tsx) 默认高度为 `h-11`，接受原生按钮参数和 `variant`。主操作用 `default`，次级用 `outline`，低强调图标操作用 `ghost`，破坏性操作用 `destructive`。没有 `size`、`asChild`、`secondary` 或 `link`。导航保留链接语义，页面内返回用当前导航回调。见[添加主机](../mobile/src/components/add-host-sheet.tsx)。

```tsx
import { X } from "lucide-react"
import { Button } from "@/components/ui/button"

export function Close({ close }: { close: () => void }) {
  return <Button type="button" aria-label="关闭" variant="ghost" className="min-w-11" onClick={close}>
    <X aria-hidden />
  </Button>
}
```

### Phone fields

[Input 和 Textarea](../mobile/src/components/ui/input.tsx) 同模块导出，接受对应原生参数。默认单行高度为 `h-11`。单行见[上限编辑](../mobile/src/components/completion-limit-editor.tsx)，多行见[历史编辑](../mobile/src/components/history-input-editor.tsx)。用原生 `label` 命名。不要把软键盘确认键一律映射为发送。失败保留草稿，只有成功后才由上层清空。

```tsx
import { useId } from "react"
import { Input, Textarea } from "@/components/ui/input"
import { Button } from "@/components/ui/button"

export function Note({ busy, error, save }: {
  busy: boolean, error?: string, save: (data: FormData) => void
}) {
  const id = useId()
  return <form aria-busy={busy} onSubmit={event => {
    event.preventDefault()
    if (!busy) save(new FormData(event.currentTarget))
  }}>
    <label htmlFor={id}>标题</label><Input id={id} name="title" required />
    <label htmlFor={id + "-body"}>正文</label>
    <Textarea id={id + "-body"} name="body" rows={4} />
    {error && <p role="alert">{error}</p>}
    <Button type="submit" disabled={busy}>{busy ? "保存中" : error ? "重试" : "保存"}</Button>
  </form>
}
```

### Phone choice

少量互斥项用 [ChoiceRail](../mobile/src/components/choice-rail.tsx)。`Choice` 需要稳定的 `id`、`name`，可带 `icon`。`onChange` 返回 ID。它是业务组合，不能当多选框或跨页导航。见[新建会话](../mobile/src/components/new-chat-screen.tsx)。选项过多时保留平台 `select`，见[语言设置](../mobile/src/components/phone-settings.tsx)。二元表单值可用带标签的原生 `checkbox`，不要用可点文本模拟。

```tsx
import { useState } from "react"
import { ChoiceRail, type Choice } from "@/components/choice-rail"

const choices: Choice[] = [{ id: "all", name: "全部" }, { id: "new", name: "未读" }]
export function Filters() {
  const [filter, setFilter] = useState("all")
  return <>
    <ChoiceRail label="筛选" value={filter} choices={choices} onChange={setFilter} />
    <label>排序<select defaultValue="time">
      <option value="time">时间</option><option value="name">名称</option>
    </select></label>
  </>
}
```

### Phone layers

独立模态层用本端 [Sheet 与 SheetTitle](../mobile/src/components/ui/sheet.tsx)。由宿主按打开状态挂载，提供 `onClose`、内容布局 `className` 与可访问标题。需要时传 `aria-busy` 或 `aria-describedby`。遮罩和焦点由组件处理，Android 返回交给宿主。已有配对或设置面板直接复用，不重复包层。

```tsx
import { Sheet, SheetTitle } from "@/components/ui/sheet"
import { Button } from "@/components/ui/button"

export function HelpSheet({ close }: { close: () => void }) {
  return <Sheet onClose={close} className="relative max-h-[85%] overflow-y-auto rounded-t-2xl bg-background p-5">
    <SheetTitle>操作说明</SheetTitle>
    <p>在设备列表中选择已配对的电脑。</p>
    <Button type="button" onClick={close}>关闭</Button>
  </Sheet>
}
```

- [AddHostSheet](../mobile/src/components/add-host-sheet.tsx) 在已有账号上下文中接收 `onURI`、`busy`、`error`、`onClose`。按[手机根](../mobile/src/components/phone-app.tsx)的打开状态挂载，关闭时由宿主管理错误清理。
- [DeliveryMenu](../mobile/src/components/delivery-menu.tsx) 选择消息投递方式，`onSelect` 返回模式，`disabled` 控制可用性，`queuedText` 仅用于已排队内容。由[输入区](../mobile/src/components/composer.tsx)执行发送，菜单不用来承载无关设置。

```tsx
import type { ComponentProps } from "react"
import { AddHostSheet } from "@/components/add-host-sheet"
import { DeliveryMenu } from "@/components/delivery-menu"

export function Pairing({ open, ...props }: ComponentProps<typeof AddHostSheet> & { open: boolean }) {
  return open ? <AddHostSheet {...props} /> : null
}

export function Delivery({ ready, choose }: {
  ready: boolean, choose: ComponentProps<typeof DeliveryMenu>["onSelect"]
}) {
  return <DeliveryMenu disabled={!ready} onSelect={choose} />
}
```

新增独立层时，先确认宿主是否已负责返回。确需自己处理时，仅在打开期间注册 [installAndroidBack](../mobile/src/lib/android-back.ts)，卸载时注销。返回处理器按注册顺序逆序执行。用 ref 保存最新的关闭回调，只让打开状态决定注册与注销。否则父级重渲染时，下层的内联回调会使它重新注册，抢先处理返回。一次返回只关最上层，下一次交还下层或根。见[输入菜单](../mobile/src/components/composer-menu.tsx)，不要重复注册现有处理器。

```tsx
import { useEffect, useRef } from "react"
import { installAndroidBack } from "@/lib/android-back"

export function useLayerBack(open: boolean, close: () => void) {
  const closeRef = useRef(close)
  closeRef.current = close
  useEffect(() => {
    if (!open) return
    return installAndroidBack(() => {
      closeRef.current()
      return true
    })
  }, [open])
}
```

### Phone answers

[PhoneMarkdown](../mobile/src/components/markdown.tsx) 用 `text` 和 `streaming` 渲染回答，`className` 用于外部布局。只显示源码时直接用代码块。参照[直接会话](../mobile/src/components/direct-chat-screen.tsx)。

```tsx
import { PhoneMarkdown } from "@/components/markdown"

export function PhoneReply({ text }: { text: string }) {
  return <PhoneMarkdown text={text} />
}
```

## CodeBlock

两端都可复制以下片段，导入分别解析到 [Web 实现](../frontend/src/components/ui/code-block.tsx)和[手机实现](../mobile/src/components/ui/code-block.tsx)。用于只读源码或差异，不能当编辑器。实际组合见 [Web Markdown 代码](../frontend/src/components/app/markdown-code.tsx)和[手机 Markdown](../mobile/src/components/markdown.tsx)。

```tsx
import { CodeBlock, CodeBlockHeader, CodeBlockTitle, CodeBlockActions,
  CodeBlockCopyButton, CodeBlockContent, CodeBlockLine, CodeBlockFooter } from "@/components/ui/code-block"

export function Source({ raw }: { raw: string }) {
  return <CodeBlock size="sm">
    <CodeBlockHeader>
      <CodeBlockTitle>配置片段</CodeBlockTitle>
      <CodeBlockActions><CodeBlockCopyButton type="button" value={raw} aria-label="复制配置" /></CodeBlockActions>
    </CodeBlockHeader>
    <CodeBlockContent lineNumbers startLine={1}>{raw}</CodeBlockContent>
    <CodeBlockFooter>只读</CodeBlockFooter>
  </CodeBlock>
}

export function Diff() {
  return <CodeBlock>
    <CodeBlockContent wrap>
      <CodeBlockLine variant="removed">旧值</CodeBlockLine>
      <CodeBlockLine variant="added">新值</CodeBlockLine>
    </CodeBlockContent>
  </CodeBlock>
}
```

| 导出 | 选择和限制 |
| --- | --- |
| `CodeBlock` | `size` 为 `default` 或 `sm`，`variant` 为 `default` 或 `destructive`。错误输出才用后者 |
| `CodeBlockHeader`、`CodeBlockTitle`、`CodeBlockActions` | 放语言或文件名与相关操作，均可传 `children`。没有标题和操作就省略头部 |
| `CodeBlockContent` | `wrap` 控制换行，默认横滚。`lineNumbers` 配合 `startLine`，字符串子节点可自动分行。不要把行号写入原文 |
| `CodeBlockLine` | 手工标行时用 `default`、`added`、`removed`、`highlighted`。自动分行也在内部用它。差异含义不能只靠颜色 |
| `CodeBlockCopyButton` | `value` 传原始字符串，保留缩进、空行和末尾换行。Web 有按钮尺寸，手机无 `size`。实际回答已有复制逻辑，不能叠加两个复制按钮 |
| `CodeBlockFooter` | `children` 放必要的来源或限制。没有额外信息就不加。它和 `CodeBlockCopyButton` 未找到直接业务调用 |

## Review

按实际交互走查。静态分隔线无需测试按下态，能点击的控件不能只看截图。记录入口、环境、操作、结果和未验项。

| 场景 | 要确认的行为 |
| --- | --- |
| 动作与输入 | 常态、悬停、按下、可见焦点、禁用和只读可区分。Tab 顺序合理，按钮可用 Enter 和空格，触摸无需悬停。输入法确认、清空、粘贴和连续提交不误发 |
| 选择与浮层 | 检查方向键、选中、展开、取消保值、Esc 或系统返回只退一层。模态隔离背景，最后一层关闭释放滚动锁。恢复到触发器，已卸载时选合理的后继焦点 |
| 反馈与恢复 | 检查加载、空、成功、失败、重试和切换后迟到的结果。通知不抢焦点。复制被拒时可手选原文，恢复权限后一次重试只写入一次 |
| 环境 | 桌面和 Web 测双品牌明暗、宽窄窗、缩放、减少动画和键盘。手机另测系统明暗、触控、软键盘和 Android 返回。宿主能力需在对应宿主确认 |
| 可读性 | 普通文字目标对比度 4.5∶1，大字及必要非文本标识 3∶1。测实际叠加背景。Web 命中目标至少 24×24 CSS px，较小目标核实适用例外，手机高频操作优先 44×44。测热区和相邻误触，不用图标尺寸替代 |

相关入口见[工作台规范](WORKBENCH_UI.md)、[手机说明](../mobile/README.md)和[测试说明](TESTING.md)。

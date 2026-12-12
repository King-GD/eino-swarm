import { Check, Circle, Loader2, Minus, X } from "lucide-react"
import { visibleTodoStatus } from "../../../lib/graph/analysis"
import type { GraphTodo, TodoStatus } from "../../../lib/graph/types"
import type { GraphTranslate } from "../../../lib/messages-graph"
import { cn } from "../../../lib/cn"

const STATUS_KEY = {
  open: "graph.todoOpen",
  doing: "graph.todoDoing",
  done: "graph.todoDone",
  failed: "graph.todoFailed",
  superseded: "graph.todoSuperseded",
} as const satisfies Record<TodoStatus, string>

function StatusIcon({ status }: { status: TodoStatus }) {
  const common = "mt-0.5 size-4 shrink-0"
  if (status === "done") return <Check className={cn(common, "text-primary")} aria-hidden />
  if (status === "failed") return <X className={cn(common, "text-destructive")} aria-hidden />
  if (status === "superseded") return <Minus className={cn(common, "text-muted-foreground")} aria-hidden />
  if (status === "doing") return <Loader2 className={cn(common, "text-primary motion-safe:animate-spin")} aria-hidden />
  return <Circle className={cn(common, "text-muted-foreground")} aria-hidden />
}

/** Ordered to-dos. Clicking one marks what it touched in the graph; done is a
 *  tick and a strikethrough, failed shows why. */
export function TodoList({ todos, subjectNames, focused, runningTurnId, t, onFocus }: {
  todos: readonly GraphTodo[]
  subjectNames: ReadonlyMap<string, string>
  focused: string | null
  runningTurnId?: string
  t: GraphTranslate
  onFocus: (id: string | null) => void
}) {
  if (!todos.length) return <p className="m-0 px-1 text-xs text-muted-foreground">{t("graph.todosEmpty")}</p>
  return (
    <ol aria-label={t("graph.todos")} className="m-0 flex list-none flex-col gap-1 p-0">
      {todos.map((todo) => {
        const about = todo.about ? subjectNames.get(todo.about) : undefined
        const pressed = focused === todo.id
        const status = visibleTodoStatus(todo, runningTurnId)
        const stale = status === "open" && todo.updated_at && Date.now() - Date.parse(todo.updated_at) >= 7 * 86400_000
        const missing = status === "done" && !todo.evidence?.some(item => !item.unavailable && (item.url || (item.thread_id && item.seq)))
        return (
          <li key={todo.id}>
            <button type="button" aria-pressed={pressed} title={t("graph.todoFocus")}
              data-status={status}
              onClick={() => onFocus(pressed ? null : todo.id)}
              className={cn(
                "flex w-full items-start gap-2 rounded-md border border-transparent px-2 py-1.5 text-left text-xs hover:bg-muted/60",
                pressed && "border-primary bg-muted/60",
              )}>
              <StatusIcon status={status} />
              <span className="min-w-0 flex-1">
                <span className={cn("block break-words", status === "done" && "text-muted-foreground line-through")}>{todo.title}</span>
                <span className={cn("text-[11px] font-medium text-muted-foreground", status === "failed" && "text-destructive",
                  (status === "done" || status === "doing") && "text-primary")}>{t(STATUS_KEY[status])}</span>
                {about ? <span className="block truncate text-[11px] text-muted-foreground">{t("graph.todoAbout", { name: about })}</span> : null}
                {stale || missing ? <span className="block text-[11px] text-muted-foreground">
                  {t(stale ? "graph.staleTodo" : "graph.checkEvidence")}
                </span> : null}
                {(status === "failed" || status === "done") && todo.result
                  ? <span className={cn("block break-words text-[11px]", status === "failed" && "text-destructive")}>{todo.result}</span> : null}
              </span>
            </button>
          </li>
        )
      })}
    </ol>
  )
}

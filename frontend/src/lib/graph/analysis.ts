import type { GraphLink, GraphSubject, GraphTodo, TodoStatus } from "./types"

/** How the ring around a subject is drawn.
 *  unanalyzed / pending: static dashed; doing: flowing dashed; settled: solid;
 *  retracted: greyed. */
export type Ring = "unanalyzed" | "pending" | "doing" | "settled" | "retracted"

/** Work left in `doing` is pending until its own turn is active. */
export function visibleTodoStatus(todo: GraphTodo, runningTurnId?: string): TodoStatus {
  const owner = todo.updated_turn_id || todo.turn_id
  return todo.status === "doing" && (!runningTurnId || owner !== runningTurnId) ? "open" : todo.status
}

/** New unresolved work reopens the subject's derived analysis ring. */
export function ringState(subject: Pick<GraphSubject, "id" | "status">, todos: readonly GraphTodo[], runningTurnId?: string): Ring {
  if (subject.status === "retracted") return "retracted"
  let any = false
  let unsettled = false
  for (const todo of todos) {
    if (todo.about !== subject.id || todo.status === "superseded") continue
    any = true
    if (visibleTodoStatus(todo, runningTurnId) === "doing") return "doing"
    if (todo.status === "open" || todo.status === "doing") unsettled = true
  }
  if (!any) return "unanalyzed"
  return unsettled ? "pending" : "settled"
}

export function ringStates(subjects: readonly GraphSubject[], todos: readonly GraphTodo[], runningTurnId?: string): Map<string, Ring> {
  return new Map(subjects.map((subject) => [subject.id, ringState(subject, todos, runningTurnId)]))
}

/** The subjects and links a to-do touched: the one it is about plus everything
 *  its settlement brought in. */
export function todoFootprint(todo: GraphTodo, subjects: readonly GraphSubject[], links: readonly GraphLink[]) {
  const nodes = new Set<string>()
  if (todo.about) nodes.add(todo.about)
  for (const subject of subjects) if (subject.found_by_todo === todo.id) nodes.add(subject.id)
  for (const link of links) {
    if (link.found_by_todo !== todo.id) continue
    nodes.add(link.from)
    nodes.add(link.to)
  }
  return nodes
}

/** To-dos that explain a subject: the ones about it and the one that found it. */
export function todosForSubject(subject: Pick<GraphSubject, "id" | "found_by_todo">, todos: readonly GraphTodo[]) {
  return todos.filter((todo) => todo.about === subject.id || todo.id === subject.found_by_todo)
}

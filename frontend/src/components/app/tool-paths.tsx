import { createContext, useMemo, type ReactNode } from "react"

import { toolPaths } from "@/lib/tool-paths"
import { useApp } from "@/store/app"
import { projectOf, useProjects } from "@/store/projects"

export const ToolPathContext = createContext(toolPaths())

/** Resolve once for both the conversation and its agent panel. Selecting
 * the project file tab must not change the meaning of a task path. */
export function ToolPathProvider({ children }: { children: ReactNode }) {
  const task = useApp((s) => s.taskWorkspace)
  const id = useApp((s) => s.threads.find((thread) => thread.id === s.activeId)?.project_id)
  const project = useProjects((s) => projectOf(s.projects, id)?.resolved_workdir)
  const paths = useMemo(() => toolPaths(task, project), [task, project])
  return <ToolPathContext value={paths}>{children}</ToolPathContext>
}

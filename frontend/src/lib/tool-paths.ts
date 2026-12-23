/** Display only. Keep the task root distinct from the current project.
 * Use the most specific binding, preferring the task on a tie. */
export function toolPaths(task = "", project = "") {
  const roots = [[task, "."], [project, "@"]].map(([path, mark]) => {
    const windows = /^(?:[a-z]:[\\/]|\\\\)/i.test(path)
    const root = (windows ? path.replaceAll("\\", "/") : path).replace(/\/+$/, "")
    const separator = windows ? "[\\\\/]" : "/"
    const literal = root.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replaceAll("/", separator)
    // Match shell tokens, including quoted arguments and assignment values.
    const token = new RegExp(`(^|[\\s"'=;|&()<>])${literal}(${separator}|(?=$|[\\s"';|&()<>]))`, "g")
    return { root, mark, windows, token }
  }).filter(({ root }) => root && !/^[a-z]:$/i.test(root))
    .sort((a, b) => b.root.length - a.root.length)

  return {
    path(value: string) {
      for (const { root, mark, windows } of roots) {
        const path = windows ? value.replaceAll("\\", "/") : value
        if (path === root || path.startsWith(root + "/")) return mark + path.slice(root.length)
      }
      return value
    },
    inline(text: string) {
      for (const { token, mark } of roots) {
        text = text.replace(token, (_, before, slash) => before + mark + (slash ? "/" : ""))
      }
      return text
    },
  }
}

export type ToolPaths = ReturnType<typeof toolPaths>

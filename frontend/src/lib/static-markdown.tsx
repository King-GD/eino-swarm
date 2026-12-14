import type { Root } from "mdast"
import { memo } from "react"
import Markdown, { type Components } from "react-markdown"
import remarkGfm from "remark-gfm"

// Peer messages belong to another workspace. Questions can be inside a
// selection button. Neither should open files, load images or add controls.
const plugins = [remarkGfm]
const components: Components = {
  a: ({ children }) => <>{children}</>,
  img: ({ alt }) => <>{alt}</>,
  input: ({ checked }) => <>{checked ? "☑" : "☐"}</>,
  table: ({ children }) => <div className="md-table"><table>{children}</table></div>,
}
const phrasing = ["strong", "em", "code", "del", "br", "img"]

export const StaticMarkdown = memo(function StaticMarkdown({ text, inline = false }: {
  text: string
  inline?: boolean
}) {
  // A bare list number or a row of dashes can itself be an option label.
  if (inline && !/[*_`~\[\\]/.test(text)) return <>{text}</>
  return (
    <Markdown remarkPlugins={plugins} components={components} allowedElements={inline ? phrasing : undefined} unwrapDisallowed>
      {text}
    </Markdown>
  )
})

// Insert the trusted source as text after parsing. A heading or table at
// the start of a message must still be the first block of its Markdown.
function peerSource(source: string) {
  return (tree: Root) => {
    const first = tree.children[0]
    if (first?.type === "paragraph" && first.children.length === 1 && first.children[0].type === "text") {
      first.children[0].value = source + first.children[0].value
    } else {
      tree.children.unshift({ type: "paragraph", children: [{ type: "text", value: source }] })
    }
  }
}

export const PeerMessage = memo(function PeerMessage({ source, body }: { source: string; body: string }) {
  return (
    <div className="md md-body min-w-0 wrap-anywhere border-l-2 border-border pl-3 text-sm">
      <Markdown remarkPlugins={[remarkGfm, [peerSource, source]]} components={components}>{body}</Markdown>
    </div>
  )
})

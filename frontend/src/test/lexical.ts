import { act } from "@testing-library/react"
import { $getRoot, $createParagraphNode, getNearestEditorFromDOMNode } from "lexical"

// jsdom lacks caret geometry for Lexical scroll handling.
Range.prototype.getBoundingClientRect ??= () => new DOMRect()

export function setDraftText(element: Element, text: string) {
  const editor = getNearestEditorFromDOMNode(element)!
  act(() => editor.update(() => {
    const block = $createParagraphNode()
    $getRoot().clear().append(block)
    block.select().insertRawText(text)
  }, { discrete: true, tag: "skip-scroll-into-view" }))
}
export function draftText(element: Element | null) {
  return getNearestEditorFromDOMNode(element!)!.getEditorState().read(() => $getRoot().getTextContent())
}

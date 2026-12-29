import { useImperativeHandle, useLayoutEffect, useRef, type KeyboardEvent, type ReactNode, type Ref } from "react"
import { useLexicalEditable } from "@lexical/react/useLexicalEditable"
import { LexicalComposer } from "@lexical/react/LexicalComposer"
import { useLexicalComposerContext } from "@lexical/react/LexicalComposerContext"
import { ContentEditable } from "@lexical/react/LexicalContentEditable"
import { PlainTextPlugin } from "@lexical/react/LexicalPlainTextPlugin"
import { HistoryPlugin } from "@lexical/react/LexicalHistoryPlugin"
import { LexicalErrorBoundary } from "@lexical/react/LexicalErrorBoundary"
import {
  $getAdjacentNode, $addUpdateTag, $createParagraphNode, $createTextNode, $createLineBreakNode, $getRoot, $getSelection,
  $isRangeSelection, $isTextNode, $isElementNode, DecoratorNode, HISTORY_PUSH_TAG,
  SKIP_SCROLL_INTO_VIEW_TAG, KEY_ENTER_COMMAND, KEY_BACKSPACE_COMMAND, KEY_DELETE_COMMAND,
  KEY_ARROW_LEFT_COMMAND, KEY_ARROW_RIGHT_COMMAND, COMMAND_PRIORITY_HIGH, COPY_COMMAND, CUT_COMMAND, PASTE_COMMAND,
  type LexicalEditor, type NodeKey, type RangeSelection,
} from "lexical"
import { atomOffset, insertAtom, removeAtom, type InlineDraft } from "@/lib/inline-draft"
import { afterImeSettles, imeOwnsKey } from "@/lib/ime"
import { useT } from "@/lib/use-t"
import { InlineQuote } from "./inline-quote"

class Atom extends DecoratorNode<ReactNode> {
  static getType() { return "inline-quote" }
  static clone(node: Atom) { return new Atom(node.id, node.text, node.__key) }
  constructor(readonly id = "", readonly text = "", key?: NodeKey) { super(key) }
  createDOM() { return document.createElement("span") }
  updateDOM() { return false }
  isInline() { return true }
  getTextContent() { return this.text }
  exportJSON() { return { ...super.exportJSON(), id: this.id, text: this.text } }
  decorate(editor: LexicalEditor) {
    const index = this.getPreviousSiblings().filter(node => node instanceof Atom).length
    return <EditableQuote index={index} atom={this} editor={editor} />
  }
}

function EditableQuote({ index, atom, editor }: { index: number; atom: Atom; editor: LexicalEditor }) {
  const editable = useLexicalEditable()
  return <InlineQuote index={index} text={atom.text} remove={editable ? () => {
    if (!editor.isEditable()) return
    // A restored editor may have no history yet. Commit its selection before removing the atom.
    editor.update(() => atom.selectPrevious(), { discrete: true, tag: SKIP_SCROLL_INTO_VIEW_TAG })
    editor.update(() => erase(atom.id), { tag: HISTORY_PUSH_TAG })
  } : undefined} />
}

// A single paragraph keeps offsets independent of the rendered snippet length.
function writeDraft(draft: InlineDraft, caret?: number) {
  const paragraph = $createParagraphNode()
  $getRoot().clear().append(paragraph)
  function append(text: string) {
    text.split("\n").forEach((line, i) => {
      if (i) paragraph.append($createLineBreakNode())
      if (line) paragraph.append($createTextNode(line))
    })
  }
  append(draft.text)
  for (const q of draft.quotes) {
    paragraph.append(new Atom(q.id, q.text))
    append(q.note ?? "")
  }
  if (caret == null) return
  let left = caret
  for (const node of paragraph.getChildren()) {
    if (!left) { paragraph.select(node.getIndexWithinParent(), node.getIndexWithinParent()); return }
    if ($isTextNode(node) && left <= node.getTextContentSize()) { node.select(left, left); return }
    left -= node instanceof Atom ? 1 : node.getTextContentSize()
  }
  paragraph.selectEnd()
}

function readDraft() {
  const draft: InlineDraft = { text: "", quotes: [] }
  const selection = $getSelection()
  // Match textarea.selectionStart for either selection direction.
  const anchor = $isRangeSelection(selection)
    ? (selection.isBackward() ? selection.focus : selection.anchor) : undefined
  let position = 0
  let caret: number | undefined
  function append(text: string) {
    const last = draft.quotes.at(-1)
    if (last) last.note = (last.note ?? "") + text
    else draft.text += text
    position += text.length
  }
  for (const [i, block] of $getRoot().getChildren().entries()) {
    if (i) append("\n")
    if (!$isElementNode(block)) continue
    for (const [j, node] of block.getChildren().entries()) {
      if (anchor?.key === block.getKey() && anchor.offset === j) caret = position
      if (anchor?.key === node.getKey()) caret = position + anchor.offset
      if (node instanceof Atom) {
        draft.quotes.push({ id: node.id, text: node.text })
        position++
      } else append(node.getTextContent())
    }
    if (anchor?.key === block.getKey() && anchor.offset === block.getChildrenSize()) caret = position
  }
  return { draft, caret }
}

function selectedAtom(selection: RangeSelection, backward: boolean) {
  const [start, end] = selection.isBackward()
    ? [selection.focus, selection.anchor] : [selection.anchor, selection.focus]
  const target = $getAdjacentNode(start, selection.isCollapsed() && backward)
  if (!(target instanceof Atom)) return
  // Ranges containing text belong to Lexical's ordinary replacement.
  if (selection.isCollapsed() || $getAdjacentNode(end, true)?.is(target)) return target
}

function erase(id: string, replacement = "") {
  const { draft } = readDraft()
  const index = draft.quotes.findIndex(q => q.id === id)
  if (index < 0) return
  // Treat replacement text as the prefix of the orphaned question.
  const note = draft.quotes[index].note ?? ""
  if (replacement) draft.quotes[index].note = replacement + note
  const next = removeAtom(draft, index)
  const caret = replacement && (!index || (replacement + note).trim())
    ? next.text.length - note.length
    : index ? atomOffset(next, index) : draft.text.length
  writeDraft(next, caret)
}

type Props = {
  value: InlineDraft
  change: (value: InlineDraft) => void
  send: (steer: boolean) => void
  disabled?: boolean
  initialCaret?: number
  focusRef?: Ref<() => void>
  captureSpeech?: Ref<() => (spoken: string) => boolean>
  editLabel?: string
  menuKey?: (e: KeyboardEvent<HTMLElement>) => void
  cancel?: () => void
  attach?: (data: DataTransfer) => boolean
  className: string
}

export function InlineEditor(props: Props) {
  return <LexicalComposer initialConfig={{
    namespace: "inline-quotes", nodes: [Atom], onError(error) { throw error },
    editable: !props.disabled, editorState: () => writeDraft(props.value),
  }}>
    <HistoryPlugin />
    <Surface {...props} />
  </LexicalComposer>
}

function Surface(props: Props) {
  const t = useT()
  const [editor] = useLexicalComposerContext()
  useImperativeHandle(props.focusRef, () => () => {
    if (!editor.isEditable()) return
    editor.getRootElement()?.focus({ preventScroll: true })
    editor.update(() => $getRoot().selectEnd(), { discrete: true, tag: SKIP_SCROLL_INTO_VIEW_TAG })
  }, [editor])
  const latest = useRef(props)
  const composing = useRef(false)
  const settle = useRef<() => void>(undefined)
  const caret = useRef(props.initialCaret)
  useImperativeHandle(props.captureSpeech, () => () => {
    const initial = editor.getEditorState().read(readDraft)
    const at = initial.caret ?? caret.current ?? atomOffset(initial.draft, initial.draft.quotes.length)
    const index = initial.draft.quotes.findIndex((_, i) => atomOffset(initial.draft, i) >= at)
    const before = index === -1 ? initial.draft.quotes.length : index
    const target = initial.draft.quotes[before - 1]
    const offset = before ? at - atomOffset(initial.draft, before - 1) - 1 : at
    return (spoken: string) => {
      if (!editor.getRootElement() || !editor.isEditable()) return false
      const { draft } = editor.getEditorState().read(readDraft)
      const i = target ? draft.quotes.findIndex(q => q.id === target.id) : -1
      if (target && i < 0) return false
      const text = target ? draft.quotes[i].note ?? "" : draft.text
      if (text !== (target ? target.note ?? "" : initial.draft.text)) return false
      const value = spoken.trim()
      const next = text.slice(0, offset) + value + text.slice(offset)
      if (target) draft.quotes[i].note = next
      else draft.text = next
      const pos = (target ? atomOffset(draft, i) + 1 : 0) + offset + value.length
      editor.update(() => writeDraft(draft, pos), { tag: HISTORY_PUSH_TAG, discrete: true })
      return true
    }
  }, [editor])
  useLayoutEffect(() => {
    latest.current = props
    editor.setEditable(!props.disabled)
    const current = editor.getEditorState().read(readDraft).draft
    const { text, quotes } = props.value
    if (text !== current.text || quotes.length !== current.quotes.length || quotes.some((q, i) => {
      const prev = current.quotes[i]
      return prev.id !== q.id || prev.text !== q.text || (prev.note ?? "") !== (q.note ?? "")
    })) {
      const pos = !quotes.length && document.activeElement === editor.getRootElement() ? text.length : undefined
      editor.update(() => writeDraft(props.value, pos), { tag: "external" })
    }
  })
  useLayoutEffect(() => {
    const root = editor.getRootElement()!
    const insert = (event: Event) => {
      if (!editor.isEditable()) return
      editor.update(() => {
        const { draft } = readDraft()
        const at = caret.current ?? atomOffset(draft, draft.quotes.length)
        writeDraft(insertAtom(draft, (event as CustomEvent<string>).detail, at), at + 1)
      }, { tag: [HISTORY_PUSH_TAG, SKIP_SCROLL_INTO_VIEW_TAG] })
      root.focus({ preventScroll: true })
    }
    root.addEventListener("insert-quote", insert)
    const off = [
      editor.registerUpdateListener(({ editorState, dirtyElements, dirtyLeaves, tags }) => {
        const state = editorState.read(readDraft)
        if (state.caret != null) caret.current = state.caret
        if (!tags.has("external") && (dirtyElements.size || dirtyLeaves.size)) latest.current.change(state.draft)
      }),
      editor.registerCommand(KEY_ENTER_COMMAND, event => {
        if (!event || imeOwnsKey(event, composing.current)) return true
        event.preventDefault()
        if (event.shiftKey) {
          const selection = $getSelection()
          if ($isRangeSelection(selection)) selection.insertLineBreak()
        } else latest.current.send(event.ctrlKey || event.metaKey)
        return true
      }, COMMAND_PRIORITY_HIGH),
      editor.registerCommand(CUT_COMMAND, event => {
        const selection = $getSelection()
        if (!$isRangeSelection(selection) || selection.isCollapsed()) return false
        const target = selectedAtom(selection, false)
        if (!target) return false
        if (!editor.dispatchCommand(COPY_COMMAND, event)) return false
        // Lexical queues the clipboard write. Queue removal after it reads the range.
        editor.update(() => erase(target.id), { tag: HISTORY_PUSH_TAG })
        return true
      }, COMMAND_PRIORITY_HIGH),
      editor.registerCommand(PASTE_COMMAND, event => {
        if (!("clipboardData" in event) || !event.clipboardData) return false
        event.preventDefault()
        const selection = $getSelection()
        if (latest.current.attach?.(event.clipboardData) || !$isRangeSelection(selection)) return true
        const text = event.clipboardData.getData("text/plain")
        if (!text) return true
        const target = !selection.isCollapsed() && selectedAtom(selection, false)
        if (target) {
          $addUpdateTag(HISTORY_PUSH_TAG)
          erase(target.id, text)
        } else selection.insertRawText(text)
        return true
      }, COMMAND_PRIORITY_HIGH),
      ...[KEY_ARROW_LEFT_COMMAND, KEY_ARROW_RIGHT_COMMAND].map((command, direction) =>
        editor.registerCommand(command, event => {
          if (event.shiftKey || event.altKey || event.ctrlKey || event.metaKey || composing.current) return false
          const selection = $getSelection()
          if (!$isRangeSelection(selection) || !selection.isCollapsed()) return false
          const target = $getAdjacentNode(selection.anchor, direction === 0)
          if (!(target instanceof Atom)) return false
          event.preventDefault()
          if (direction) target.selectNext(0, 0)
          else target.selectPrevious()
          return true
        }, COMMAND_PRIORITY_HIGH)),
      ...[KEY_BACKSPACE_COMMAND, KEY_DELETE_COMMAND].map((command, direction) =>
        editor.registerCommand(command, event => {
          const selection = $getSelection()
          if (!$isRangeSelection(selection) || imeOwnsKey(event, composing.current)) return false
          const target = selectedAtom(selection, direction === 0)
          if (!target) return false
          event.preventDefault()
          $addUpdateTag(HISTORY_PUSH_TAG)
          erase(target.id)
          return true
        }, COMMAND_PRIORITY_HIGH)),
    ]
    if (caret.current != null && editor.isEditable()) {
      root.focus({ preventScroll: true })
      editor.update(() => writeDraft(latest.current.value, caret.current), { tag: SKIP_SCROLL_INTO_VIEW_TAG })
    }
    return () => {
      settle.current?.()
      root.removeEventListener("insert-quote", insert)
      off.forEach(fn => fn())
    }
  }, [editor])
  return <PlainTextPlugin ErrorBoundary={LexicalErrorBoundary} placeholder={null}
    contentEditable={<ContentEditable
      className={"inline-editor " + props.className}
      role="textbox" aria-multiline aria-label={props.editLabel ?? t("composer.placeholder")} aria-disabled={props.disabled}
      data-edit-draft={props.editLabel ? "true" : undefined}
      data-slot={props.editLabel ? undefined : "composer-input"}
      data-testid={props.editLabel ? undefined : "composer-input"}
      onKeyDownCapture={event => {
        if (imeOwnsKey(event.nativeEvent, composing.current)) return
        props.menuKey?.(event)
        if (event.defaultPrevented) { event.stopPropagation(); return }
        if (!event.ctrlKey || event.shiftKey) return
        if (event.key !== "Home" && event.key !== "End") return
        event.preventDefault()
        editor.update(() => {
          const block = $getRoot().getFirstChild()
          if ($isElementNode(block)) {
            if (event.key === "Home") block.select(0, 0)
            else block.selectEnd()
          }
        })
      }}
      onCompositionStart={() => { settle.current?.(); composing.current = true }}
      onCompositionEnd={() => { settle.current = afterImeSettles(() => { composing.current = false }) }}
      onKeyDown={e => { if (e.key === "Escape" && !imeOwnsKey(e.nativeEvent, composing.current)) props.cancel?.() }}
    />} />
}

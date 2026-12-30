import { insertSpeechText } from "@/lib/speech-text"
import { resizeComposerArea } from "@/lib/composer-chrome"
import { useImperativeHandle, useLayoutEffect, useRef, type KeyboardEvent, type ReactNode, type Ref } from "react"
import { useLexicalEditable } from "@lexical/react/useLexicalEditable"
import { LexicalComposer } from "@lexical/react/LexicalComposer"
import { useLexicalComposerContext } from "@lexical/react/LexicalComposerContext"
import { ContentEditable } from "@lexical/react/LexicalContentEditable"
import { PlainTextPlugin } from "@lexical/react/LexicalPlainTextPlugin"
import { HistoryPlugin } from "@lexical/react/LexicalHistoryPlugin"
import { LexicalErrorBoundary } from "@lexical/react/LexicalErrorBoundary"
import {
  $createRangeSelectionFromDom, $setSelection, CLEAR_HISTORY_COMMAND, $getAdjacentNode, $addUpdateTag, $createParagraphNode, $createTextNode, $createLineBreakNode, $getRoot, $getSelection,
  $isRangeSelection, $isTextNode, $isElementNode, DecoratorNode, HISTORY_PUSH_TAG,
  SKIP_SCROLL_INTO_VIEW_TAG, KEY_ENTER_COMMAND, KEY_BACKSPACE_COMMAND, KEY_DELETE_COMMAND,
  KEY_ARROW_LEFT_COMMAND, KEY_ARROW_RIGHT_COMMAND, COMMAND_PRIORITY_HIGH, COPY_COMMAND, CUT_COMMAND, PASTE_COMMAND,
  CONTROLLED_TEXT_INSERTION_COMMAND, REMOVE_TEXT_COMMAND, DELETE_CHARACTER_COMMAND, DELETE_WORD_COMMAND, DELETE_LINE_COMMAND,
  type LexicalEditor, type NodeKey,
} from "lexical"
import { atomOffset, insertAtom, replaceQuoteRange, type InlineDraft } from "@/lib/inline-draft"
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
  const range = $isRangeSelection(selection) ? selection : undefined
  let position = 0
  let anchor: number | undefined
  let focus: number | undefined
  function locate(key: string, child?: number) {
    if (range?.anchor.key === key && (child == null || range.anchor.offset === child))
      anchor = position + (child == null ? range.anchor.offset : 0)
    if (range?.focus.key === key && (child == null || range.focus.offset === child))
      focus = position + (child == null ? range.focus.offset : 0)
  }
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
      locate(block.getKey(), j)
      locate(node.getKey())
      if (node instanceof Atom) {
        draft.quotes.push({ id: node.id, text: node.text })
        position++
      } else append(node.getTextContent())
    }
    locate(block.getKey(), block.getChildrenSize())
  }
  return range?.isBackward() ? { draft, caret: focus, end: anchor, size: position } : { draft, caret: anchor, end: focus, size: position }
}

// Snapshot both boundaries before Lexical merges text around removed decorators.
function quoteEdit(replacement = "", backward?: boolean) {
  const selection = $getSelection()
  if (!$isRangeSelection(selection)) return
  if (selection.isCollapsed()) {
    if (backward == null) return
    const target = $getAdjacentNode(selection.anchor, backward)
    if (target instanceof Atom) return () => erase(target.id)
    return
  }
  const { draft, caret, end } = readDraft()
  if (caret == null || end == null) return
  const edit = replaceQuoteRange(draft, caret, end, replacement)
  if (edit) return () => writeDraft(edit.draft, edit.caret)
}

function applyQuoteEdit(replacement = "", backward?: boolean) {
  const apply = quoteEdit(replacement, backward)
  if (!apply) return false
  $addUpdateTag(HISTORY_PUSH_TAG)
  apply()
  return true
}

function deleteByRange(unit: "word" | "line", backward: boolean) {
  const selection = $getSelection()
  if (!$isRangeSelection(selection)) return false
  if (!selection.isCollapsed()) return applyQuoteEdit()

  // Let Lexical measure and delete the native range, including soft wraps.
  // Repair ownership in the same update only if that range consumed an atom.
  const before = readDraft()
  if (!before.draft.quotes.length || before.caret == null) return false
  if (unit === "word") selection.deleteWord(backward)
  else selection.deleteLine(backward)
  const after = readDraft()
  if (after.draft.quotes.length < before.draft.quotes.length) {
    const removed = before.size - after.size
    const start = backward ? before.caret - removed : before.caret
    const edit = replaceQuoteRange(before.draft, start, start + removed, "")
    if (edit) {
      $addUpdateTag(HISTORY_PUSH_TAG)
      writeDraft(edit.draft, edit.caret)
    }
  }
  return true
}

function erase(id: string) {
  const { draft } = readDraft()
  const index = draft.quotes.findIndex(q => q.id === id)
  if (index < 0) return
  const start = atomOffset(draft, index)
  const edit = replaceQuoteRange(draft, start, start + 1, "")
  if (edit) writeDraft(edit.draft, edit.caret)
}

type Props = {
  value: InlineDraft
  change: (value: InlineDraft) => void
  send: (steer: boolean) => void
  disabled?: boolean
  prediction?: string
  goal?: boolean
  slashOpen?: boolean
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
  const explicit = useRef(false)
  type Recording = {id?: string; invalid?: boolean; tail?: string}
  const migration = useRef<Recording>({})
  const caret = useRef(props.initialCaret)
  useImperativeHandle(props.captureSpeech, () => () => {
    const initial = editor.getEditorState().read(readDraft)
    const at = initial.caret ?? caret.current ?? atomOffset(initial.draft, initial.draft.quotes.length)
    const index = initial.draft.quotes.findIndex((_, i) => atomOffset(initial.draft, i) >= at)
    const before = index === -1 ? initial.draft.quotes.length : index
    const move: Recording = {}
    migration.current = move
    if (!initial.draft.quotes.length && at === initial.draft.text.length && initial.caret === initial.end)
      move.tail = initial.draft.text
    let target = initial.draft.quotes[before - 1]
    const offset = before ? at - atomOffset(initial.draft, before - 1) - 1 : at
    return (spoken: string) => {
      if (move.invalid || move !== migration.current || !editor.getRootElement() || !editor.isEditable()) return false
      const { draft } = editor.getEditorState().read(readDraft)
      if (move.id) target = {id: move.id, text:"", note:initial.draft.text}
      const i = target ? draft.quotes.findIndex(q => q.id === target.id) : -1
      if (target && i < 0) return false
      const text = target ? draft.quotes[i].note ?? "" : draft.text
      const original = target ? target.note ?? "" : initial.draft.text
      if (text !== original && (move.tail !== text || draft.quotes.length !== (move.id ? 1 : 0))) return false
      const {text: next, caret: end} = insertSpeechText(text, original, offset, spoken)
      if (target) draft.quotes[i].note = next
      else draft.text = next
      const pos = (target ? atomOffset(draft, i) + 1 : 0) + end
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
      migration.current.invalid = true
      const pos = !quotes.length && document.activeElement === editor.getRootElement() ? text.length : undefined
      if (!text && !quotes.length) explicit.current = false
      editor.update(() => writeDraft(props.value, pos), { tag: "external", discrete:true })
      if (!text && !quotes.length) editor.dispatchCommand(CLEAR_HISTORY_COMMAND,undefined)
    }
  })
  useLayoutEffect(() => {
    const root = editor.getRootElement()!
    const insert = (event: Event) => {
      if (!editor.isEditable()) return
      editor.update(() => {
        const dom = window.getSelection()
        if (dom && root.contains(dom.anchorNode)) {
          const live = $createRangeSelectionFromDom(dom, editor)
          if (live) $setSelection(live)
        }
        const { draft, caret: liveAt } = readDraft()
        const prepend = !draft.quotes.length && !explicit.current
        const at = prepend ? 0 : liveAt ?? caret.current ?? atomOffset(draft, draft.quotes.length)
        const next = insertAtom(draft, (event as CustomEvent<string>).detail, at)
        if (prepend && !migration.current.id) migration.current.id = next.quotes[0]?.id
        explicit.current = true
        writeDraft(next, prepend ? draft.text.length+1 : at+1)
      }, { tag: [HISTORY_PUSH_TAG, SKIP_SCROLL_INTO_VIEW_TAG] })
      root.focus({ preventScroll: true })
    }
    function checkInput() {
      const move = migration.current
      if (move.tail == null) return
      const dom = window.getSelection()
      if (!dom?.isCollapsed) move.invalid = true
      const before = editor.getEditorState().read(readDraft)
      if (before.caret != null && (before.caret !== before.size || before.end !== before.caret))
        move.invalid = true
    }
    root.addEventListener("beforeinput",checkInput,true)
    root.addEventListener("insert-quote", insert)
    const off = [
      editor.registerUpdateListener(({ editorState, dirtyElements, dirtyLeaves, tags }) => {
        const state = editorState.read(readDraft)
        const move = migration.current
        if (move.tail != null && !move.invalid && (dirtyElements.size || dirtyLeaves.size)) {
          const segment = move.id ? state.draft.quotes.find(q=>q.id===move.id)?.note ?? "" : state.draft.text
          if (!segment.startsWith(move.tail)) move.invalid = true
          else move.tail = segment
        }
        if (state.caret != null) caret.current = state.caret
        if (!tags.has("external") && (dirtyElements.size || dirtyLeaves.size)) latest.current.change(state.draft)
      }),
      editor.registerCommand(KEY_ENTER_COMMAND, event => {
        if (!event || imeOwnsKey(event, composing.current)) return true
        event.preventDefault()
        if (event.shiftKey) {
          const selection = $getSelection()
          if ($isRangeSelection(selection) && !applyQuoteEdit("\n")) selection.insertLineBreak()
        } else latest.current.send(event.ctrlKey || event.metaKey)
        return true
      }, COMMAND_PRIORITY_HIGH),
      editor.registerCommand(CONTROLLED_TEXT_INSERTION_COMMAND, value => {
        const text = typeof value === "string" ? value : value.dataTransfer?.getData("text/plain") ?? value.data
        return text ? applyQuoteEdit(text) : false
      }, COMMAND_PRIORITY_HIGH),
      editor.registerCommand(REMOVE_TEXT_COMMAND, () => applyQuoteEdit(), COMMAND_PRIORITY_HIGH),
      editor.registerCommand(DELETE_CHARACTER_COMMAND, backward => applyQuoteEdit("", backward), COMMAND_PRIORITY_HIGH),
      editor.registerCommand(DELETE_WORD_COMMAND, backward => deleteByRange("word", backward), COMMAND_PRIORITY_HIGH),
      editor.registerCommand(DELETE_LINE_COMMAND, backward => deleteByRange("line", backward), COMMAND_PRIORITY_HIGH),
      editor.registerCommand(CUT_COMMAND, event => {
        const apply = quoteEdit()
        if (!apply) return false
        if (!editor.dispatchCommand(COPY_COMMAND, event)) return false
        // Lexical queues the clipboard write. Queue removal after it reads the range.
        editor.update(apply, { tag: HISTORY_PUSH_TAG })
        return true
      }, COMMAND_PRIORITY_HIGH),
      editor.registerCommand(PASTE_COMMAND, event => {
        if (!("clipboardData" in event) || !event.clipboardData) return false
        event.preventDefault()
        const selection = $getSelection()
        if (latest.current.attach?.(event.clipboardData) || !$isRangeSelection(selection)) return true
        const text = event.clipboardData.getData("text/plain")
        if (!text) return true
        checkInput()
        if (!applyQuoteEdit(text)) selection.insertRawText(text)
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
          if (!applyQuoteEdit("", direction === 0)) return false
          event.preventDefault()
          return true
        }, COMMAND_PRIORITY_HIGH)),
    ]
    if (caret.current != null && editor.isEditable()) {
      root.focus({ preventScroll: true })
      editor.update(() => writeDraft(latest.current.value, caret.current), { tag: SKIP_SCROLL_INTO_VIEW_TAG })
    }
    return () => {
      settle.current?.()
      root.removeEventListener("beforeinput",checkInput,true)
      root.removeEventListener("insert-quote", insert)
      off.forEach(fn => fn())
    }
  }, [editor])
  useLayoutEffect(() => {
    const el = editor.getRootElement()
    if (!el) return
    if (!props.goal) el.removeAttribute("spellcheck")
    // The main editor and hint share a CSS-sized row. A fixed pixel height
    // would leave dead space or clip text when wrapping or font size changes.
    const resize = () => {
      const capped = props.editLabel
        ? resizeComposerArea(el, { composing: composing.current, maxPx: 320 })
        : el.scrollHeight > el.clientHeight + 1
      if (capped == null) return
      el.classList.toggle("thin-scrollbar", capped)
      el.classList.toggle("composer-scroll-fit", !capped)
    }
    resize()
    if (typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(resize)
    observer.observe(el)
    return () => observer.disconnect()
  }, [editor, props.value,props.editLabel,props.goal])
  return <PlainTextPlugin ErrorBoundary={LexicalErrorBoundary} placeholder={null}
    contentEditable={<ContentEditable
      className={"inline-editor bg-transparent " + props.className}
      role="textbox" aria-multiline aria-label={props.editLabel ?? t("composer.placeholder")} aria-disabled={props.disabled}
      data-edit-draft={props.editLabel ? "true" : undefined}
      data-slot={props.editLabel ? undefined : "composer-input"}
      data-testid={props.editLabel ? undefined : "composer-input"}
      data-empty={!props.value.text && !props.value.quotes.length ? "true" : undefined}
      data-prediction={props.prediction ? "true" : undefined}
      data-slash-open={props.slashOpen || undefined}
      data-goal-draft={props.goal || undefined}
      spellCheck={props.goal ? false : undefined}
      aria-expanded={props.slashOpen}
      aria-controls={props.slashOpen ? "slash-menu" : undefined}
      onPointerUp={()=>{explicit.current=true}}
      onKeyUp={e=>{if (/^(Arrow|Home|End)/.test(e.key)) explicit.current=true}}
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

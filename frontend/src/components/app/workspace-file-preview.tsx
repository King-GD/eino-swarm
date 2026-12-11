import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react"

import { FilePreviewDialog } from "@/components/app/file-preview"
import {
  WorkspaceFileOpenProvider,
  type OpenWorkspaceFile,
  type OpenWorkspaceFileOptions,
} from "@/components/app/workspace-file-open"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { api } from "@/lib/api"
import type { FileLocation } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { chooseWorkspaceFile } from "@/lib/workspace-file-ref"
import { useApp } from "@/store/app"
import { useSettingsSheet } from "@/store/settings-sheet"
import {
  activeWorkbenchTab,
  matchesDeletedFile,
  useWorkspaceWorkbench,
  type WorkbenchFileTab,
} from "@/store/workspace-workbench"

type ModalPreview = {
  threadId: string
  path: string
  location?: FileLocation
  citeRoot?: string
  pin?: boolean
  choices?: string[]
  /** Set only when an actively visible inline tab falls back across a resize below 1120px. */
  fromInlineTabId?: string
}

function taskPreviewLocation(): FileLocation | undefined {
  const { fileScope, fileView } = useApp.getState()
  if (fileScope === "task" && fileView?.root) return { scope: "task", root: fileView.root }
  return undefined
}

function focusInlineWorkbenchControl(preferTab = false): boolean {
  if (typeof document === "undefined") return false
  const expand = document.querySelector<HTMLElement>('[data-testid="file-workbench"] [data-testid="file-preview-expand"]')
  const tab = document.querySelector<HTMLElement>('[data-testid="file-workbench"] [role="tab"][aria-selected="true"]')
  const target = preferTab ? (tab ?? expand) : (expand ?? tab)
  if (!target) return false
  target.focus({ preventScroll: true })
  return document.activeElement === target
}

function isDocumentFocusLost(): boolean {
  if (typeof document === "undefined") return false
  const active = document.activeElement
  return !active || active === document.body || active === document.documentElement
}

/** The file tree and conversation links share the inline workbench on wide
 *  viewports (>= 1120px) and an independent modal dialog on narrow viewports. */
export function WorkspaceFilePreview({
  workbench,
  onCiteFile,
  children,
}: {
  workbench?: { wide: boolean; visible: boolean; open?: () => void }
  onCiteFile?: (path: string, location?: FileLocation, citeRoot?: string) => void
  children: ReactNode
}) {
  const threadId = useApp((s) => s.activeId)
  const canReveal = useApp((s) => Boolean(s.meta?.capabilities?.reveal))
  const settingsOpen = useSettingsSheet((s) => s.open)
  const hasWorkbench = Boolean(workbench)
  const wide = workbench?.wide ?? false
  const inlineVisible = Boolean(workbench?.visible) && !settingsOpen
  const workbenchThreadId = useWorkspaceWorkbench((s) => s.threadId)
  const workbenchTabs = useWorkspaceWorkbench((s) => s.tabs)
  const workbenchActiveTabId = useWorkspaceWorkbench((s) => s.activeTabId)
  const workbenchExpanded = useWorkspaceWorkbench((s) => s.expanded)

  const [preview, setPreview] = useState<ModalPreview>()
  const returnFocus = useRef<{ element: HTMLElement | null; fromTree: boolean }>({
    element: null,
    fromTree: false,
  })
  const keepReturnFocus = useRef(false)
  const citedToComposer = useRef<{ path: string; location?: FileLocation; citeRoot?: string } | null>(null)
  const ticket = useRef(0)
  const workbenchRef = useRef(workbench)
  workbenchRef.current = workbench

  const restoreOpenerFocus = useCallback((onlyIfLost = false) => {
    const { element, fromTree } = returnFocus.current
    returnFocus.current = { element: null, fromTree: false }
    if (onlyIfLost && !isDocumentFocusLost()) return
    if (element?.isConnected) {
      element.focus({ preventScroll: true })
      return
    }
    if (fromTree && typeof document !== "undefined") {
      document
        .querySelector<HTMLElement>('[data-testid="side-panel"] [data-testid="file-tree"]')
        ?.focus({ preventScroll: true })
    }
  }, [])

  useEffect(() => {
    ticket.current += 1
    citedToComposer.current = null
    setPreview(undefined)
    returnFocus.current = { element: null, fromTree: false }
    if (hasWorkbench) useWorkspaceWorkbench.getState().syncThread(threadId)
  }, [threadId, hasWorkbench])

  useEffect(() => {
    // Subscribe synchronously so two batched deletions in one turn both prune
    // choices or active modals instead of coalescing to only the final item.
    return useWorkspaceWorkbench.subscribe((state, prevState) => {
      const deleted = state.lastDeleted
      if (!deleted || deleted.seq === prevState.lastDeleted?.seq) return
      setPreview((current) => {
        if (!current) return current
        if (current.choices) {
          const remaining = current.choices.filter(
            (choice) =>
              !matchesDeletedFile(
                { threadId: current.threadId, path: choice, location: current.location },
                deleted,
              ),
          )
          return remaining.length === 0
            ? undefined
            : remaining.length === current.choices.length
              ? current
              : { ...current, choices: remaining }
        }
        return matchesDeletedFile(current, deleted) ? undefined : current
      })
    })
  }, [])

  // Restore focus to the opener (e.g. file-tree) once closing the last inline
  // workbench tab commits the render, unless another connected control outside
  // the workbench already owns focus (e.g. Escape pressed on a header button).
  const prevWorkbench = useRef({ threadId, count: 0 })
  const currentTabCount = hasWorkbench && threadId && workbenchThreadId === threadId ? workbenchTabs.length : 0
  useLayoutEffect(() => {
    const prev = prevWorkbench.current
    prevWorkbench.current = { threadId, count: currentTabCount }
    if (!hasWorkbench) return
    if (prev.threadId === threadId && prev.count > 0 && currentTabCount === 0) {
      restoreOpenerFocus(true)
    }
  }, [hasWorkbench, threadId, currentTabCount, restoreOpenerFocus])

  const commitOpen = useCallback(
    (id: string, resolved: string, location?: FileLocation, citeRoot?: string, pin?: boolean) => {
      const currentWorkbench = workbenchRef.current
      if (currentWorkbench?.wide) {
        setPreview(undefined)
        useWorkspaceWorkbench.getState().openFile(id, resolved, { location, citeRoot, pin })
        currentWorkbench.open?.()
        return
      }
      setPreview({ threadId: id, path: resolved, location, citeRoot })
    },
    [],
  )

  const open = useCallback<OpenWorkspaceFile>(async (path, options) => {
    const id = useApp.getState().activeId
    if (!id || !path) return
    const mine = ++ticket.current
    keepReturnFocus.current = false
    if (options?.returnFocus) {
      returnFocus.current = {
        element: options.returnFocus,
        fromTree: Boolean(options.returnFocus.closest?.('[data-testid="file-tree"]')),
      }
    } else if (!hasWorkbench) {
      returnFocus.current = { element: null, fromTree: false }
    }
    let location = previewLocation(options)
    const citeRoot = options?.listed ? options.citeRoot : undefined
    let resolved = path
    const appState = useApp.getState()
    const listedInTaskFiles =
      appState.fileScope === "task" && appState.files.some((file) => !file.dir && file.path === path)
    if (!options?.listed && !listedInTaskFiles) {
      try {
        const found = await api.searchFiles(id, path, location)
        if (mine !== ticket.current || useApp.getState().activeId !== id) return
        if (!location && found.file_view?.root) {
          location = { scope: "task", root: found.file_view.root }
        }
        const match = chooseWorkspaceFile(path, found.files)
        if (match.status === "many") {
          setPreview({ threadId: id, path, location, citeRoot, pin: options?.pin, choices: match.paths })
          return
        }
        resolved = match.path
      } catch {
        if (mine !== ticket.current || useApp.getState().activeId !== id) return
      }
    }
    if (mine !== ticket.current || useApp.getState().activeId !== id) return
    commitOpen(id, resolved, location, citeRoot, options?.pin)
  }, [hasWorkbench, commitOpen])

  const shown = preview && preview.threadId === threadId ? preview : undefined
  const activeTab = workbench
    ? activeWorkbenchTab(
        { threadId: workbenchThreadId, tabs: workbenchTabs, activeTabId: workbenchActiveTabId },
        threadId,
      )
    : undefined

  // Keep an actively viewed inline document visible if the window shrinks below
  // 1120px and the docked side panel unmounts; background tabs, Settings cover,
  // and foreground choice/narrow modals stay untouched.
  const hasForegroundModal = Boolean(shown && !shown.fromInlineTabId)
  const lastVisibleInlineTab = useRef<WorkbenchFileTab | undefined>(undefined)
  useLayoutEffect(() => {
    const prev = lastVisibleInlineTab.current
    const visibleNow =
      !hasForegroundModal && !settingsOpen && wide && (inlineVisible || workbenchExpanded)
        ? activeTab
        : undefined
    lastVisibleInlineTab.current = visibleNow
    if (settingsOpen) {
      if (useWorkspaceWorkbench.getState().expanded) {
        useWorkspaceWorkbench.getState().setExpanded(false)
      }
    } else if (!wide && prev && prev.threadId === threadId && !hasForegroundModal) {
      if (useWorkspaceWorkbench.getState().expanded) {
        useWorkspaceWorkbench.getState().setExpanded(false)
      }
      setPreview({
        threadId: prev.threadId,
        path: prev.path,
        location: prev.location,
        citeRoot: prev.citeRoot,
        fromInlineTabId: prev.id,
      })
    } else if (wide) {
      setPreview((current) => (current?.fromInlineTabId ? undefined : current))
    }
  }, [activeTab, hasForegroundModal, inlineVisible, settingsOpen, threadId, wide, workbenchExpanded])

  const standaloneModal = !settingsOpen && shown && !shown.choices ? shown : undefined
  const expandedTab = !shown && !settingsOpen && wide && workbenchExpanded ? activeTab : undefined
  const modalPreviewOpen = Boolean(standaloneModal || expandedTab)

  const flushModalCitation = (): boolean => {
    const cited = citedToComposer.current
    if (!cited) return false
    citedToComposer.current = null
    onCiteFile?.(cited.path, cited.location, cited.citeRoot)
    if (typeof document !== "undefined") {
      document.querySelector<HTMLElement>('[data-testid="composer-input"]')?.focus({ preventScroll: true })
    }
    return true
  }

  return (
    <WorkspaceFileOpenProvider open={threadId ? open : null} modalPreviewOpen={modalPreviewOpen}>
      {children}
      {shown?.choices ? (
        <WorkspaceFileChoices
          name={shown.path}
          paths={shown.choices}
          onChoose={(path) => {
            keepReturnFocus.current = true
            setPreview(undefined)
            commitOpen(shown.threadId, path, shown.location, shown.citeRoot, shown.pin)
          }}
          onClose={() => setPreview(undefined)}
          onReturnFocus={() => {
            if (keepReturnFocus.current) {
              keepReturnFocus.current = false
              if (workbenchRef.current?.wide) {
                focusInlineWorkbenchControl(true)
              }
              return
            }
            restoreOpenerFocus()
          }}
        />
      ) : null}
      {standaloneModal ? (
        <FilePreviewDialog
          key={`modal:${standaloneModal.threadId}:${standaloneModal.fromInlineTabId ?? standaloneModal.path}`}
          threadId={standaloneModal.threadId}
          path={standaloneModal.path}
          location={standaloneModal.location}
          citeRoot={standaloneModal.citeRoot}
          canReveal={canReveal}
          onReveal={(path) => {
            void api.reveal(standaloneModal.threadId, path, standaloneModal.location).catch(() => undefined)
          }}
          onCite={
            onCiteFile
              ? (path, location, citeRoot) => {
                  citedToComposer.current = { path, location, citeRoot }
                  setPreview(undefined)
                }
              : undefined
          }
          onClose={() => {
            const originTabId = standaloneModal.fromInlineTabId
            setPreview(undefined)
            if (originTabId) {
              useWorkspaceWorkbench.getState().closeTab(originTabId)
            }
          }}
          onReturnFocus={() => {
            if (useApp.getState().activeId !== standaloneModal.threadId) {
              citedToComposer.current = null
              return
            }
            if (flushModalCitation()) return
            const resumedInline =
              Boolean(standaloneModal.fromInlineTabId) &&
              Boolean(workbenchRef.current?.wide) &&
              useWorkspaceWorkbench.getState().tabs.some((tab) => tab.id === standaloneModal.fromInlineTabId)
            if (resumedInline) {
              if (workbenchRef.current?.visible && !useSettingsSheet.getState().open) {
                focusInlineWorkbenchControl(true)
              }
              return
            }
            restoreOpenerFocus()
          }}
        />
      ) : null}
      {expandedTab ? (
        <FilePreviewDialog
          key={`expanded:${expandedTab.id}`}
          threadId={expandedTab.threadId}
          path={expandedTab.path}
          location={expandedTab.location}
          citeRoot={expandedTab.citeRoot}
          canReveal={canReveal}
          onReveal={(path) => {
            void api.reveal(expandedTab.threadId, path, expandedTab.location).catch(() => undefined)
          }}
          onCite={
            onCiteFile
              ? (path, location, citeRoot) => {
                  citedToComposer.current = { path, location, citeRoot }
                  useWorkspaceWorkbench.getState().setExpanded(false)
                }
              : undefined
          }
          onClose={() => {
            useWorkspaceWorkbench.getState().setExpanded(false)
          }}
          onReturnFocus={() => {
            if (useApp.getState().activeId !== expandedTab.threadId) {
              citedToComposer.current = null
              return
            }
            if (flushModalCitation()) return
            const store = useWorkspaceWorkbench.getState()
            if (store.tabs.length > 0) {
              if (workbenchRef.current?.wide && workbenchRef.current?.visible && !useSettingsSheet.getState().open) {
                focusInlineWorkbenchControl()
              }
              return
            }
            restoreOpenerFocus()
          }}
        />
      ) : null}
    </WorkspaceFileOpenProvider>
  )
}

function previewLocation(options: OpenWorkspaceFileOptions | undefined): FileLocation | undefined {
  if (options?.listed) return options.location
  return taskPreviewLocation()
}

function WorkspaceFileChoices({ name, paths, onChoose, onClose, onReturnFocus }: {
  name: string
  paths: readonly string[]
  onChoose: (path: string) => void
  onClose: () => void
  onReturnFocus: () => void
}) {
  const t = useT()
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose() }}>
      <DialogContent
        data-testid="workspace-file-choices"
        className="flex max-h-[70dvh] w-[calc(100%-2rem)] max-w-lg flex-col gap-0 overflow-hidden p-0"
        onCloseAutoFocus={(event) => { event.preventDefault(); onReturnFocus() }}
      >
        <header className="border-b px-5 py-4 pr-12">
          <DialogTitle className="break-all leading-5">{name}</DialogTitle>
          <DialogDescription className="mt-1">{t("files.chooseMatch")}</DialogDescription>
        </header>
        <ul className="thin-scrollbar min-h-0 flex-1 overflow-auto p-2">
          {paths.map((path) => (
            <li key={path}>
              <Button
                variant="ghost"
                className="h-auto w-full justify-start whitespace-normal break-all px-3 py-2 text-left"
                aria-label={t("files.openPreview", { path })}
                onClick={() => onChoose(path)}
              >
                {path}
              </Button>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  )
}

import * as TooltipPrimitive from "@radix-ui/react-tooltip"
import { ChevronRight, Paperclip, Plus, Wrench } from "lucide-react"
import { useEffect, useId, useLayoutEffect, useRef, useState, type PointerEvent } from "react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { composerToolPlacement } from "@/lib/composer-menu"
import { switchingComposerPopup } from "@/lib/use-composer-popup"
import { useT } from "@/lib/use-t"
import { openSettings } from "@/store/settings-sheet"

import { ComposerTools } from "./composer-tools"

const actionClass = "flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-sm hover:bg-accent focus-visible:bg-accent disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0"

export function ComposerAddMenu({
  disabled, attachDisabled, onAttach, open, onOpenChange,
}: {
  disabled?: boolean
  attachDisabled?: boolean
  onAttach: () => void
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const t = useT()
  const toolsId = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const hint = useRef<HTMLDivElement>(null)
  const [content, setContent] = useState<HTMLDivElement | null>(null)
  const toolsButton = useRef<HTMLButtonElement>(null)
  const filter = useRef<HTMLInputElement>(null)
  const hoverTimer = useRef<number>(undefined)
  const nextFocus = useRef<"filter" | "tools">(undefined)
  const writes = useRef({ tail: Promise.resolve(true), pending: 0 }).current
  const settingsVisit = useRef<AbortController | null>(null)
  const openingSettings = useRef(false)
  const [hintOpen, setHintOpen] = useState(false)
  const [toolsMode, setToolsMode] = useState<"hover" | "explicit">()
  const toolsOpen = toolsMode !== undefined
  const [placement, setPlacement] = useState<ReturnType<typeof composerToolPlacement>>()
  const popupOpen = open && !disabled

  function cancelHover() {
    window.clearTimeout(hoverTimer.current)
  }

  useEffect(() => {
    if (open && disabled) onOpenChange(false)
  }, [open, disabled, onOpenChange])

  useEffect(() => {
    if (popupOpen) {
      openingSettings.current = false
      return () => {
        cancelHover()
        settingsVisit.current?.abort()
        settingsVisit.current = null
      }
    }
    setToolsMode(undefined)
    setPlacement(undefined)
    nextFocus.current = undefined
  }, [popupOpen])

  useLayoutEffect(() => {
    const anchor = trigger.current
    const toolsRow = toolsButton.current
    if (!popupOpen || !content || !anchor || !toolsRow) return
    const toolbar = anchor.closest(".composer-toolbar") ?? anchor
    const hover = window.matchMedia?.("(hover: hover)")
    const measure = () => {
      const rect = content.getBoundingClientRect()
      const controls = Array.from(toolbar.querySelectorAll<HTMLElement>(
        ":scope > :not(.wb-composer-actions, input[type=hidden]), :scope > .wb-composer-actions > :not(input[type=hidden])",
      )).flatMap((control) => {
        resize.observe(control)
        const bounds = control.getBoundingClientRect()
        return bounds.width > 0 && bounds.height > 0 && getComputedStyle(control).visibility === "visible" ? [bounds] : []
      })
      const next = composerToolPlacement(rect, toolsRow.getBoundingClientRect(), toolbar.getBoundingClientRect(),
        window.innerWidth, window.innerHeight, hover?.matches ?? false, controls)
      next.left -= rect.left
      next.top -= rect.top
      setPlacement((current) => current?.left === next.left && current.top === next.top &&
        current.width === next.width && current.height === next.height && current.drillIn === next.drillIn ? current : next)
      if (next.drillIn) {
        cancelHover()
        setToolsMode((mode) => mode === "hover" ? undefined : mode)
      }
    }
    const resize = new ResizeObserver(measure)
    measure()
    resize.observe(content)
    resize.observe(toolbar)
    resize.observe(toolsRow)
    // Radix updates the wrapper transform after measuring its collision boundary.
    const moved = new MutationObserver(measure)
    if (content.parentElement) moved.observe(content.parentElement, { attributes: true, attributeFilter: ["style"] })
    moved.observe(toolbar, { childList: true, subtree: true })
    window.addEventListener("resize", measure)
    window.addEventListener("scroll", measure, true)
    hover?.addEventListener("change", measure)
    return () => {
      resize.disconnect()
      moved.disconnect()
      window.removeEventListener("resize", measure)
      window.removeEventListener("scroll", measure, true)
      hover?.removeEventListener("change", measure)
    }
  }, [popupOpen, content])

  useLayoutEffect(() => {
    const target = nextFocus.current === "filter" ? filter.current : nextFocus.current === "tools" ? toolsButton.current : null
    if (target) {
      target.focus({ preventScroll: true })
      nextFocus.current = undefined
    }
  }, [toolsOpen, placement])

  function changeOpen(next: boolean) {
    cancelHover()
    setHintOpen(false)
    onOpenChange(next)
  }

  function leaveHint(event: PointerEvent) {
    const button = trigger.current?.getBoundingClientRect()
    const tooltip = hint.current?.getBoundingClientRect()
    if (!button || !tooltip) return
    const { clientX: x, clientY: y } = event
    // Keep Radix's hover corridor between the two surfaces. A pointer jump
    // beyond both may leave without another move for Radix to observe.
    if (x < Math.min(button.left, tooltip.left) || x > Math.max(button.right, tooltip.right) ||
        y < Math.min(button.top, tooltip.top) || y > Math.max(button.bottom, tooltip.bottom)) {
      setHintOpen(false)
    }
  }

  function showTools(mode: "hover" | "explicit", focus: boolean) {
    cancelHover()
    if (focus) {
      if (filter.current) filter.current.focus({ preventScroll: true })
      else nextFocus.current = "filter"
    }
    setToolsMode(mode)
  }

  function closeTools(restoreFocus: boolean) {
    cancelHover()
    settingsVisit.current?.abort()
    settingsVisit.current = null
    if (restoreFocus) nextFocus.current = "tools"
    setToolsMode(undefined)
  }

  function scheduleHover(event: PointerEvent, show: boolean) {
    if (!placement || placement.drillIn || event.pointerType !== "mouse") return
    cancelHover()
    if (show ? toolsOpen : toolsMode !== "hover") return
    hoverTimer.current = window.setTimeout(() => {
      if (show) showTools("hover", false)
      else closeTools(Boolean(filter.current?.closest("section")?.contains(document.activeElement)))
    }, show ? 120 : 200)
  }

  function lockToolPreview() {
    if (toolsMode === "hover") showTools("explicit", false)
  }

  async function visitSettings() {
    if (settingsVisit.current) return
    showTools("explicit", false)
    const visit = new AbortController()
    settingsVisit.current = visit
    let tail = writes.pending ? writes.tail : undefined
    let saved = true
    while (tail && !visit.signal.aborted) {
      saved = (await tail) && saved
      tail = tail === writes.tail ? undefined : writes.tail
    }
    if (visit.signal.aborted) return
    if (!saved) {
      settingsVisit.current = null
      return
    }
    openingSettings.current = true
    changeOpen(false)
    openSettings("tools")
  }

  const drillIn = placement?.drillIn ?? true
  const showPanel = toolsOpen && placement
  return (
    <Popover open={popupOpen} onOpenChange={changeOpen}>
      <TooltipPrimitive.Root open={hintOpen && !popupOpen && !disabled} onOpenChange={(next) => setHintOpen(next && !popupOpen)}>
        <TooltipPrimitive.Trigger asChild>
          <PopoverTrigger asChild>
            <Button
              ref={trigger}
              type="button"
              variant="ghost"
              size="icon-sm"
              disabled={disabled}
              data-testid="composer-add"
              onPointerLeave={leaveHint}
              aria-label={t("composer.add")}
              className="composer-add pointer-events-auto shrink-0 rounded-full"
            >
              <Plus aria-hidden />
            </Button>
          </PopoverTrigger>
        </TooltipPrimitive.Trigger>
        <TooltipPrimitive.Portal>
          <TooltipPrimitive.Content
            ref={hint}
            data-testid="composer-add-tooltip"
            side="top"
            sideOffset={8}
            collisionPadding={8}
            onPointerLeave={leaveHint}
            className="composer-add-tooltip"
          >
            {t("composer.addHint")}
            <TooltipPrimitive.Arrow width={10} height={5} className="fill-[var(--composer-add-tooltip-bg)]" />
          </TooltipPrimitive.Content>
        </TooltipPrimitive.Portal>
      </TooltipPrimitive.Root>

      <PopoverContent
        ref={setContent}
        side="top"
        align="start"
        collisionPadding={12}
        data-composer-popup="tools"
        aria-label={t("composer.add")}
        className="z-[80] w-[min(210px,calc(100vw-24px))] overflow-visible p-0"
        onCloseAutoFocus={(event) => {
          if (openingSettings.current || switchingComposerPopup(trigger.current, "tools")) event.preventDefault()
        }}
        onEscapeKeyDown={(event) => {
          if (!toolsOpen) return
          event.preventDefault()
          closeTools(true)
        }}
        onKeyDown={(event) => {
          if (!toolsOpen || event.key !== "ArrowLeft" || event.target === filter.current || event.nativeEvent.isComposing) return
          const panel = filter.current?.closest("section")
          if (!panel?.contains(event.target as Node)) return
          event.preventDefault()
          closeTools(true)
        }}
      >
        <div data-testid="composer-add-menu" className={`composer-add-surface p-1 ${showPanel && drillIn ? "invisible" : ""}`}>
          <button
            type="button"
            className={actionClass}
            disabled={attachDisabled}
            onClick={() => {
              changeOpen(false)
              onAttach()
            }}
          >
            <Paperclip aria-hidden />
            {t("composer.attach")}
          </button>
          <hr aria-hidden="true" className="my-1 border-border" />
          <button
            ref={toolsButton}
            type="button"
            className={actionClass}
            data-testid="composer-tools"
            aria-expanded={toolsOpen}
            aria-controls={toolsId}
            onPointerEnter={(event) => scheduleHover(event, true)}
            onPointerLeave={(event) => scheduleHover(event, false)}
            onClick={(event) => {
              if (event.detail !== 0 && toolsMode === "explicit") closeTools(false)
              else showTools("explicit", drillIn || event.detail === 0)
            }}
            onKeyDown={(event) => {
              if (event.key !== "ArrowRight") return
              event.preventDefault()
              showTools("explicit", true)
            }}
          >
            <Wrench aria-hidden />
            {t("composer.tools")}
            <ChevronRight aria-hidden className="ml-auto text-muted-foreground" />
          </button>
        </div>
        {showPanel ? (
          <ComposerTools
            id={toolsId}
            filterRef={filter}
            writes={writes}
            onSettings={visitSettings}
            onBack={drillIn ? () => closeTools(true) : undefined}
            onPointerEnter={cancelHover}
            onPointerLeave={(event) => scheduleHover(event, false)}
            onInteract={lockToolPreview}
            style={{
              position: "absolute",
              left: placement.left,
              top: placement.top,
              width: placement.width,
              height: placement.height,
            }}
          />
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

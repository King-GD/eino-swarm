import { Code2, Ellipsis, FoldHorizontal, Moon, Sun, UnfoldHorizontal } from "lucide-react"
import { useRef, useState } from "react"

import { isDark } from "@/components/app/app-chrome"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { toggleContentWidth, toggleTranscriptMode } from "@/lib/appearance"
import { requestDesktopUpdateCheck } from "@/components/app/desktop-update"
import { desktopShell, uniqueSurfaces } from "@/lib/shell"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"

/** 应用菜单 (App menu): the … at the bottom of the icon rail, above
 *  Settings. Width, developer view and who else is connected live here;
 *  the title bar keeps status, terminal and the side panel. */
export function ChromeMenu({
  onToggleTheme,
  onToggleLocale,
}: {
  onToggleTheme: () => void
  onToggleLocale: () => void
}) {
  const t = useT()
  const [renderContent, setRenderContent] = useState(true)
  const handoff = useRef(false)
  const theme = useApp((s) => s.theme)
  const version = useApp((s) => s.meta?.version ?? "")
  const clients = useApp((s) => s.meta?.clients)
  const contentWidth = useApp((s) => s.contentWidth)
  const transcriptMode = useApp((s) => s.transcriptMode)
  const setAppearance = useApp((s) => s.setAppearance)
  const dark = isDark(theme)
  const wide = contentWidth === "full"
  const developer = transcriptMode === "developer"
  const shared =
    (clients?.length ?? 0) >= 2
      ? uniqueSurfaces(clients)
          .map((surface) =>
            surface === "desktop" || surface === "web" || surface === "tui"
              ? t(`surface.${surface}`)
              : surface,
          )
          .join(" · ")
      : ""
  const itemClass =
    "flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-(length:--chrome-font-size) hover:bg-accent"
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          className="text-sidebar-foreground"
          aria-label={t("sidebar.appMenu")}
          style={{
            width: "var(--sidebar-row-height)",
            height: "var(--sidebar-row-height)",
          }}
        >
          <Ellipsis />
        </Button>
      </DropdownMenuTrigger>
      {renderContent ? <DropdownMenuContent
        onCloseAutoFocus={(event) => {
          if (!handoff.current) return
          event.preventDefault()
          handoff.current = false
          setRenderContent(true)
        }}
        side="top"
        align="start"
        aria-label={t("sidebar.appMenu")}
        className="wb-menu w-max min-w-44 max-w-72 max-h-(--radix-dropdown-menu-content-available-height) overflow-y-auto"
      >
        <DropdownMenuItem
          aria-pressed={wide}
          className={itemClass}
          onSelect={() => setAppearance({ contentWidth: toggleContentWidth(contentWidth) })}
        >
          {wide ? (
            <FoldHorizontal className="size-3.5 shrink-0" />
          ) : (
            <UnfoldHorizontal className="size-3.5 shrink-0" />
          )}
          {wide ? t("header.switchToStandard") : t("header.switchToWide")}
        </DropdownMenuItem>
        <DropdownMenuItem
          aria-pressed={developer}
          className={itemClass}
          onSelect={() => setAppearance({ transcriptMode: toggleTranscriptMode(transcriptMode) })}
        >
          <Code2 className="size-3.5 shrink-0" />
          {developer ? t("header.switchToUser") : t("header.switchToDeveloper")}
        </DropdownMenuItem>
        <DropdownMenuItem className={itemClass} onSelect={onToggleTheme}>
          {dark ? <Sun className="size-3.5 shrink-0" /> : <Moon className="size-3.5 shrink-0" />}
          {t("header.switchTheme")}
        </DropdownMenuItem>
        <DropdownMenuItem className={itemClass} onSelect={onToggleLocale}>
          {t("header.switchLanguage")}
        </DropdownMenuItem>
        {desktopShell() ? (
          <DropdownMenuItem
            className={itemClass}
            onSelect={() => {
              // Returning focus to the menu trigger dismisses the nonmodal update notice.
              handoff.current = true
              setRenderContent(false)
              requestDesktopUpdateCheck()
            }}
          >
            {t("sidebar.checkUpdate")}
          </DropdownMenuItem>
        ) : null}
        {shared || version ? (
          <div className="mt-1 border-t">
            {shared ? (
              <p
                data-testid="shared-clients"
                className="px-2 py-1.5 text-(length:--chrome-font-size) text-muted-foreground"
              >
                {t("header.shared", { where: shared })}
              </p>
            ) : null}
            {version ? (
              <Tooltip>
                <TooltipTrigger asChild>
                  <p
                    data-testid="app-version"
                    className="truncate px-2 py-1.5 text-(length:--chrome-font-size) text-muted-foreground"
                    onPointerMove={(event) => {
                      const row = event.currentTarget
                      if (row.scrollWidth <= row.clientWidth) event.preventDefault()
                    }}
                  >
                    {t("sidebar.version", { version })}
                  </p>
                </TooltipTrigger>
                <TooltipContent
                  variant="bordered"
                  side="right"
                  align="end"
                  sideOffset={12}
                  collisionPadding={8}
                  className="wb-menu max-w-[min(36ch,var(--radix-tooltip-content-available-width))] font-mono text-balance break-all"
                >
                  {version}
                </TooltipContent>
              </Tooltip>
            ) : null}
          </div>
        ) : null}
      </DropdownMenuContent> : null}
    </DropdownMenu>
  )
}

import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { showBrandLaunch } from "@/lib/brand-launch"
import { syncWindowBackground } from "@/lib/window-bg"
import { applyTheme, useApp } from "@/store/app"
import { App } from "@/App"
import "@/index.css"
import { applyAppearance, readAppearance } from "@/lib/appearance"
import { applyLocale, readLocalePref } from "@/lib/i18n"
import { installTitlebarZoom } from "@/lib/titlebar"

// The native title bar is hidden, so a double-click on the app chrome has to
// ask the window to zoom. Dragging is already native; this is only zoom.
applyTheme(useApp.getState().theme)
applyLocale(readLocalePref())
applyAppearance(readAppearance())
void syncWindowBackground()
installTitlebarZoom()
showBrandLaunch()

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)

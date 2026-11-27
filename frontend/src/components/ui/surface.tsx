import { createContext, useContext, type ReactNode } from "react"

/** Radix portals menus, lists and dialogs to <body>, out of reach of a
 *  descendant selector. A surface that restyles its popups names itself here;
 *  the ui Content components stamp that name as data-surface. */
const SurfaceContext = createContext<string | undefined>(undefined)

export function SurfaceProvider({ value, children }: { value: string; children: ReactNode }) {
  return <SurfaceContext.Provider value={value}>{children}</SurfaceContext.Provider>
}

export function useSurface(): string | undefined {
  return useContext(SurfaceContext)
}

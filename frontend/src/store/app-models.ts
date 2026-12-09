import { api } from "@/lib/api"
import type { Meta } from "@/lib/types"

import { useApp } from "./app"

let generation = 0
type Catalog = Awaited<ReturnType<typeof api.models>>

export function modelCatalog(catalog: Catalog) {
  return { models: catalog.models, modelsRevision: catalog.models_revision }
}

export async function modelCatalogForRevision(revision?: number, current?: number): Promise<Catalog | undefined> {
  if (revision === current) return undefined
  const listed = await api.models().catch(() => undefined)
  // A publication between the two reads belongs to another snapshot.
  return listed?.models_revision === revision ? listed : undefined
}

/** Reload meta and the model list together. A slow earlier answer must not
 *  overwrite a newer one: after sign-out it would bring the server's models
 *  back into the picker. */
export async function refreshMetaAndModels(): Promise<void> {
  const mine = ++generation
  const baseline = useApp.getState().models
  const [meta, listed] = await Promise.all([api.meta(), api.models()])
  if (mine !== generation) return
  useApp.setState((s) => s.models !== baseline && s.modelsRevision !== listed.models_revision
    ? {}
    : { meta, ...modelCatalog(listed) })
}

/** Remember that the first-run welcome was answered. Only this field is sent,
 *  so nothing else in the settings is touched. */
export async function dismissWelcome(): Promise<void> {
  await api.saveSettings({ ui: { welcome_dismissed: true } })
  useApp.setState((state) => state.meta
    ? { meta: { ...state.meta, ui: { ...(state.meta.ui as Meta["ui"]), welcome_dismissed: true } as Meta["ui"] } }
    : {})
}

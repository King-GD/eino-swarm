import { api } from "@/lib/api"
import type { Meta } from "@/lib/types"

import { useApp } from "./app"

let session = 0
let latestRefresh = 0
type Catalog = Awaited<ReturnType<typeof api.models>>

function sameCatalog(a?: Meta, b?: Meta) {
  return a?.product_mode === b?.product_mode &&
    a?.model_policy?.mode === b?.model_policy?.mode &&
    a?.models_revision === b?.models_revision &&
    a?.account_models?.state === b?.account_models?.state
}

/** A sidebar poll can publish a new account before its model list is available.
 * Check the catalog itself even when the list identity has not changed. */
export function catalogReadGuard() {
  const mine = session
  const baseline = useApp.getState().meta
  return (incoming?: Meta) => {
    const current = useApp.getState().meta
    return mine === session && (sameCatalog(current, baseline) || (!!incoming && sameCatalog(current, incoming)))
  }
}

/** A confirmed logout invalidates earlier reads, even if signed-out metadata
 * arrived first. Only the server can supply the replacement revision. */
export function invalidateSignedOutCatalog(bootMeta?: Meta) {
  session++
  const { meta: current, models } = useApp.getState()
  let meta = current ?? bootMeta
  if (meta?.product_mode !== "fofa") return
  const confirmed = meta.account_models?.state === "signed_out"
  if (confirmed && meta.account_models?.reason === "rejected") {
    meta = { ...meta, account_models: { ...meta.account_models, reason: undefined } }
  }
  if (current && confirmed && !models.some((model) => model.source === "account")) {
    if (meta !== current) useApp.setState({ meta })
    return
  }
  useApp.setState({
    meta: confirmed ? meta : { ...meta, account_models: undefined, models_revision: undefined },
    models: models.filter((model) => model.source !== "account"),
    modelsRevision: undefined,
  })
}

export function modelCatalog(catalog: Catalog) {
  return { models: catalog.models, modelsRevision: catalog.models_revision }
}

export function catalogSnapshot(meta: Meta, listed: Catalog) {
  // A list fetched across a publication must be retried by the sidebar.
  if (meta.models_revision !== listed.models_revision) return { meta }
  return { meta, ...modelCatalog(listed) }
}

export async function modelCatalogForRevision(revision?: number, current?: number): Promise<Catalog | undefined> {
  if (revision === current) return undefined
  const listed = await api.models().catch(() => undefined)
  // A publication between the two reads belongs to another snapshot.
  return listed?.models_revision === revision ? listed : undefined
}

/** Reload meta and the model list together. A slow earlier answer must not
 *  overwrite a newer one: after sign-out it would bring the server's models
 *  back into the picker. Return the receipt only for a published, matching
 *  pair so a manual retry cannot act on an older cached rejection. */
export async function refreshMetaAndModels(): Promise<Meta | undefined> {
  const mine = ++latestRefresh
  const canPublish = catalogReadGuard()
  const baseline = useApp.getState().models
  const [meta, listed] = await Promise.all([api.meta(), api.models()])
  if (mine !== latestRefresh || !canPublish(meta)) return
  const current = useApp.getState()
  if (current.models !== baseline && current.modelsRevision !== listed.models_revision) return
  const snapshot = catalogSnapshot(meta, listed)
  useApp.setState(snapshot)
  return "models" in snapshot ? meta : undefined
}

/** Remember that the first-run welcome was answered. Only this field is sent,
 *  so nothing else in the settings is touched. */
export async function dismissWelcome(): Promise<void> {
  await api.saveSettings({ ui: { welcome_dismissed: true } })
  useApp.setState((state) => state.meta
    ? { meta: { ...state.meta, ui: { ...(state.meta.ui as Meta["ui"]), welcome_dismissed: true } as Meta["ui"] } }
    : {})
}

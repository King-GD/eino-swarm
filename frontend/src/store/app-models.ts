import { showLoginGate } from "@/lib/account-models"
import { api } from "@/lib/api"
import { RemoteStatusOwner, type RemoteStatusSnapshot } from "@/lib/remote-status-owner"
import { desktopShell } from "@/lib/shell"
import type { Meta } from "@/lib/types"

import { useApp } from "./app"

export const desktopAccount = new RemoteStatusOwner((signal) => api.remoteStatus(signal), () => {
  const meta = useApp.getState().meta
  return desktopShell() && showLoginGate(meta) ? meta : undefined
}, refreshMetaAndModels)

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

function approvedAttempt() {
  const { status, attempt, cancelRequested } = desktopAccount.getSnapshot()
  return status?.login?.state === "authorized" && !cancelRequested ? attempt : undefined
}

// Capture approval before either read starts. A pending read that arrives
// after approval may still carry the rejection from an appearance save.
export function beginCatalogRead() {
  const canPublish = catalogReadGuard()
  const attempt = approvedAttempt()

  function needsConfirmation(meta: Meta) {
    return attempt?.revision !== undefined && approvedAttempt() === attempt &&
      meta.models_revision !== undefined && meta.models_revision !== attempt.revision &&
      meta.account_models?.state === "signed_out" && meta.account_models.reason === "rejected"
  }

  async function modelCatalogForRevision(meta: Meta, current?: number) {
    // An equal cached revision can predate approval or come from a separate read.
    if (meta.models_revision === current && !(canPublish(meta) && needsConfirmation(meta))) return
    const listed = await api.models().catch(() => undefined)
    return listed?.models_revision === meta.models_revision ? listed : undefined
  }

  function confirm(meta: Meta, listed: Catalog) {
    const current = useApp.getState()
    if (current.meta === meta && current.models === listed.models &&
      listed.models_revision === meta.models_revision && needsConfirmation(meta)) {
      desktopAccount.finishAttempt()
    }
  }

  return { canPublish, modelCatalogForRevision, confirm }
}

/** Reload meta and the model list together. A slow earlier answer must not
 *  overwrite a newer one: after sign-out it would bring the server's models
 *  back into the picker. Return the receipt only for a published, matching
 *  pair so a manual retry cannot act on an older cached rejection. */
export async function refreshMetaAndModels(retry?: RemoteStatusSnapshot): Promise<Meta | undefined> {
  const mine = ++latestRefresh
  const read = beginCatalogRead()
  const baseline = useApp.getState().models
  const [meta, listed] = await Promise.all([api.meta(), api.models()])
  if (retry && retry !== desktopAccount.getSnapshot()) return
  if (mine !== latestRefresh || !read.canPublish(meta)) return
  const current = useApp.getState()
  if (current.models !== baseline && current.modelsRevision !== listed.models_revision) return
  const snapshot = catalogSnapshot(meta, listed)
  useApp.setState(snapshot)
  if (!("models" in snapshot)) return
  read.confirm(meta, listed)
  return meta
}

/** Remember that the first-run welcome was answered. Only this field is sent,
 *  so nothing else in the settings is touched. */
export async function dismissWelcome(): Promise<void> {
  await api.saveSettings({ ui: { welcome_dismissed: true } })
  useApp.setState((state) => state.meta
    ? { meta: { ...state.meta, ui: { ...(state.meta.ui as Meta["ui"]), welcome_dismissed: true } as Meta["ui"] } }
    : {})
}

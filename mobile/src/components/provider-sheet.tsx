import { Loader2, X } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { installAndroidBack } from "@/lib/android-back"
import type { AccountPresentation } from "@/lib/account-presentation"
import {
  blankProvider,
  isPersonalProvider,
  type DirectProvider,
  saveProviders,
} from "@/lib/direct-provider"
import { cn } from "@/lib/cn"
import { t } from "@/lib/i18n"
import { discoverModels } from "@/lib/openai-client"
import { httpBaseURL, ModelCallError, normalizeApiStyle, redact } from "@/lib/openai-wire"

const levels = ["chat", "responses"] as const

/** The same fields as desktop Settings → Models, plus which OpenAI-compatible
 *  wire this phone should call. The key stays on the device. */
export function ProviderSheet({
  providers,
  onClose,
  onChange,
  discover = discoverModels,
  hasProfile = false,
  presentation = "official",
  onPresentation,
}: {
  providers: DirectProvider[]
  onClose: () => void
  onChange: (next: DirectProvider[]) => void
  discover?: typeof discoverModels
  hasProfile?: boolean
  presentation?: AccountPresentation
  onPresentation?: (value: AccountPresentation) => void
}) {
  const official = hasProfile && presentation !== "full"
  const listed = official ? providers.filter((row) => !isPersonalProvider(row)) : providers
  const [editing, setEditing] = useState<DirectProvider | null>(
    providers.length === 0 && !official ? blankProvider() : null,
  )
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [pendingRemove, setPendingRemove] = useState<string | null>(null)
  const [leaveOfficial, setLeaveOfficial] = useState(false)

  const commit = (next: DirectProvider[]) => {
    onChange(saveProviders(next))
  }

  const askRemove = (id: string) => {
    const row = providers.find((item) => item.id === id)
    if (!row || !isPersonalProvider(row)) return
    setPendingRemove(id)
  }

  const removeNow = (id: string) => {
    const row = providers.find((item) => item.id === id)
    if (!row || !isPersonalProvider(row) || pendingRemove !== id) return
    commit(providers.filter((item) => item.id !== id))
    setPendingRemove(null)
    setEditing((current) => (current?.id === id ? null : current))
  }

  const choosePresentation = (next: AccountPresentation) => {
    if (next === presentation) return
    if (next === "full") {
      setLeaveOfficial(true)
      return
    }
    setLeaveOfficial(false)
    onPresentation?.(next)
  }

  useEffect(
    () =>
      installAndroidBack(() => {
        if (leaveOfficial) {
          setLeaveOfficial(false)
          return true
        }
        if (!pendingRemove) return false
        setPendingRemove(null)
        return true
      }),
    [leaveOfficial, pendingRemove],
  )
  useEffect(() => {
    if (!official) return
    setEditing((current) => (current && isPersonalProvider(current) ? null : current))
  }, [official])

  const save = () => {
    if (!editing || !isPersonalProvider(editing)) return
    if (!httpBaseURL(editing.baseURL)) {
      setError(t("chat.badUrl"))
      return
    }
    const nextRow = {
      ...editing,
      api: normalizeApiStyle(editing.api),
      baseURL: httpBaseURL(editing.baseURL) ?? editing.baseURL,
    }
    const rest = providers.filter((row) => row.id !== nextRow.id)
    commit([...rest, nextRow])
    onClose()
  }

  const runDiscover = async () => {
    if (!editing || !isPersonalProvider(editing)) return
    const current = editing
    setError("")
    setBusy(true)
    try {
      const names = await discover(current)
      setEditing((prev) => {
        if (!prev || prev.id !== current.id) return prev
        return {
          ...prev,
          catalog: names,
          model: prev.model.trim() || names[0] || "",
        }
      })
    } catch (err) {
      const detail =
        err instanceof ModelCallError && err.message && err.message !== "empty"
          ? redact(err.message, current.apiKey)
          : ""
      setError(detail && detail !== "bad-url" ? detail : t("chat.discoverFailed"))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-40 flex w-full min-w-0 max-w-full flex-col justify-end overflow-x-hidden">
      <button
        type="button"
        className="absolute inset-0 bg-foreground/40"
        aria-label={t("home.close")}
        onClick={onClose}
      />
      <div
        role="dialog"
        aria-labelledby="provider-sheet-title"
        data-testid="provider-sheet"
        className="relative z-10 flex w-full min-w-0 max-w-full max-h-[85%] flex-col overflow-x-hidden overflow-y-hidden rounded-t-2xl border border-border bg-background pb-[env(safe-area-inset-bottom)]"
      >
        <div className="flex items-center justify-between px-5 pb-1 pt-3">
          <h2 id="provider-sheet-title" className="text-lg font-semibold tracking-tight">
            {editing ? (providers.some((row) => row.id === editing.id) ? t("chat.edit") : t("chat.add")) : t("chat.models")}
          </h2>
          <Button
            type="button"
            variant="ghost"
            className="size-10 shrink-0 px-0"
            aria-label={t("home.close")}
            onClick={onClose}
          >
            <X className="size-5" aria-hidden />
          </Button>
        </div>
        {editing ? (
          <form
            className="flex min-h-0 min-w-0 w-full flex-1 flex-col gap-3 overflow-x-hidden overflow-y-auto px-5 pb-5"
            onSubmit={(e) => {
              e.preventDefault()
              save()
            }}
          >
            <Field label={t("chat.name")}>
              <Input
                aria-label={t("chat.name")}
                className="text-base"
                value={editing.label}
                onChange={(e) => setEditing({ ...editing, label: e.target.value })}
              />
            </Field>
            <Field label={t("chat.baseUrl")}>
              <Input
                aria-label={t("chat.baseUrl")}
                className="text-base"
                value={editing.baseURL}
                placeholder={t("chat.baseUrlPlaceholder")}
                autoCapitalize="off"
                autoCorrect="off"
                spellCheck={false}
                onChange={(e) => setEditing({ ...editing, baseURL: e.target.value })}
              />
            </Field>
            <Field label={t("chat.apiKey")} hint={t("chat.apiKeyHint")}>
              <Input
                aria-label={t("chat.apiKey")}
                className="text-base"
                type="password"
                autoComplete="off"
                value={editing.apiKey}
                onChange={(e) => setEditing({ ...editing, apiKey: e.target.value })}
              />
            </Field>
            <Field label={t("chat.api")}>
              <select
                aria-label={t("chat.api")}
                className="h-10 w-full min-w-0 max-w-full rounded-md border border-input bg-background px-3 text-base"
                value={editing.api}
                onChange={(e) =>
                  setEditing({ ...editing, api: normalizeApiStyle(e.target.value) })
                }
              >
                {levels.map((level) => (
                  <option key={level} value={level}>
                    {level === "responses" ? t("chat.apiResponses") : t("chat.apiChat")}
                  </option>
                ))}
              </select>
            </Field>
            <Field label={t("chat.defaultModel")}>
              <div className="flex flex-col gap-2">
                <Button
                  type="button"
                  variant="outline"
                  disabled={busy || !editing.baseURL.trim()}
                  onClick={() => void runDiscover()}
                >
                  {busy ? <Loader2 className="size-4 motion-safe:animate-spin" aria-hidden /> : null}
                  {busy ? t("chat.discovering") : t("chat.discover")}
                </Button>
                {editing.catalog.length > 0 ? (
                  <select
                    aria-label={t("chat.defaultModel")}
                    className="h-10 w-full min-w-0 max-w-full rounded-md border border-input bg-background px-3 text-base"
                    value={editing.model || editing.catalog[0]}
                    onChange={(e) => setEditing({ ...editing, model: e.target.value })}
                  >
                    {unique([editing.model, ...editing.catalog]).map((name) => (
                      <option key={name} value={name}>
                        {name}
                      </option>
                    ))}
                  </select>
                ) : (
                  <Input
                    aria-label={t("chat.defaultModel")}
                    className="text-base"
                    value={editing.model}
                    placeholder={t("chat.typeModel")}
                    onChange={(e) => setEditing({ ...editing, model: e.target.value })}
                  />
                )}
              </div>
            </Field>
            <Field label={t("chat.ocrModel")}>
              <Input aria-label={t("chat.ocrModel")} className="text-base" value={editing.ocrModel ?? ""}
                onChange={event => setEditing({ ...editing, ocrModel: event.target.value })} />
            </Field>
            <Field label={t("chat.listed")} hint={t("chat.listedHint")}>
              <input
                type="checkbox"
                aria-label={t("chat.listed")}
                className="size-4"
                checked={editing.enabled !== false}
                onChange={(e) => setEditing({ ...editing, enabled: e.target.checked })}
              />
            </Field>
            <Field label={t("chat.timeout")}>
              <Input
                aria-label={t("chat.timeout")}
                className="text-base"
                type="number"
                min={10}
                value={editing.timeoutSeconds}
                onChange={(e) =>
                  setEditing({ ...editing, timeoutSeconds: Number(e.target.value) })
                }
              />
            </Field>
            {error ? (
              <p className="text-sm text-destructive" role="alert">
                {error}
              </p>
            ) : null}
            <div className="flex gap-2">
              <Button type="submit" className="flex-1">
                {t("chat.save")}
              </Button>
              {providers.some((row) => row.id === editing.id) ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() =>
                    pendingRemove === editing.id ? removeNow(editing.id) : askRemove(editing.id)
                  }
                >
                  {pendingRemove === editing.id ? t("chat.removeConfirm") : t("chat.remove")}
                </Button>
              ) : null}
            </div>
            {providers.length > 0 ? (
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setPendingRemove(null)
                  setEditing(null)
                }}
              >
                {t("chat.models")}
              </Button>
            ) : null}
          </form>
        ) : (
          <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-5 pb-5">
            {hasProfile ? (
              <div role="radiogroup" aria-label={t("account.presentationTitle")} className="flex gap-2">
                <button type="button" role="radio" aria-checked={presentation !== "full"} className="h-9 flex-1 rounded-md border border-input bg-background text-sm" onClick={() => choosePresentation("official")}>{t("account.presentationOfficial")}</button>
                <button type="button" role="radio" aria-checked={presentation === "full"} className="h-9 flex-1 rounded-md border border-input bg-background text-sm" onClick={() => choosePresentation("full")}>{t("account.presentationFull")}</button>
              </div>
            ) : null}
            {leaveOfficial ? (
              <div role="alertdialog" aria-labelledby="leave-official-title" aria-describedby="leave-official-body" className="flex flex-col gap-3 rounded-xl border border-input p-3">
                <p id="leave-official-title" className="text-sm font-medium">{t("account.presentationLeaveTitle")}</p>
                <p id="leave-official-body" className="text-sm text-muted-foreground">{t("account.presentationLeaveBody")}</p>
                <div className="flex gap-2">
                  <Button type="button" variant="outline" className="flex-1" onClick={() => setLeaveOfficial(false)}>{t("account.presentationLeaveCancel")}</Button>
                  <Button type="button" className="flex-1" onClick={() => { setLeaveOfficial(false); onPresentation?.("full") }}>{t("account.presentationLeaveConfirm")}</Button>
                </div>
              </div>
            ) : null}
            <ul className="flex flex-col gap-2">
              {listed.map((row) => {
                const personal = isPersonalProvider(row)
                const name = row.displayLabel || row.label || row.id
                const armed = pendingRemove === row.id
                return (
                  <li key={row.id} className="flex flex-col gap-2 rounded-xl bg-muted px-3 py-2">
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        className="flex min-w-0 flex-1 flex-col text-left"
                        disabled={!personal}
                        onClick={() => {
                          setError("")
                          setPendingRemove(null)
                          setEditing(row)
                        }}
                      >
                        <span
                          className={cn(
                            "truncate text-sm font-medium",
                            row.enabled === false && "text-muted-foreground",
                          )}
                        >
                          {name}
                        </span>
                        <span className="truncate text-xs text-muted-foreground">
                          {personal ? (row.model || row.baseURL) + " · " + (row.api === "responses" ? t("chat.apiResponses") : t("chat.apiChat")) : t("account.managed")}
                        </span>
                      </button>
                      <input
                        type="checkbox"
                        aria-label={t("chat.listedName", { name })}
                        className="size-4 shrink-0"
                        disabled={!personal}
                        checked={row.enabled !== false}
                        onChange={(e) => {
                          commit(
                            providers.map((item) =>
                              item.id === row.id ? { ...item, enabled: e.target.checked } : item,
                            ),
                          )
                        }}
                      />
                      {personal && !armed ? (
                        <Button
                          type="button"
                          variant="outline"
                          className="h-10 shrink-0 px-3"
                          aria-label={t("chat.removeName", { name })}
                          onClick={() => askRemove(row.id)}
                        >
                          {t("chat.remove")}
                        </Button>
                      ) : null}
                    </div>
                    {personal && armed ? (
                      <div className="flex gap-2">
                        <Button
                          type="button"
                          variant="ghost"
                          className="h-auto min-h-10 flex-1 whitespace-normal px-3"
                          onClick={() => setPendingRemove(null)}
                        >
                          {t("chat.removeCancel")}
                        </Button>
                        <Button
                          type="button"
                          variant="destructive"
                          className="h-auto min-h-10 flex-1 whitespace-normal px-3"
                          onClick={() => removeNow(row.id)}
                        >
                          {t("chat.removeConfirm")}
                        </Button>
                      </div>
                    ) : null}
                  </li>
                )
              })}
            </ul>
            {official ? null : (
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setPendingRemove(null)
                  setEditing(blankProvider())
                }}
              >
                {t("chat.add")}
              </Button>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

function Field({
  label,
  hint,
  children,
}: {
  label: string
  hint?: string
  children: ReactNode
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-sm">{label}</span>
      {children}
      {hint ? <p className="text-xs text-muted-foreground">{hint}</p> : null}
    </div>
  )
}

function unique(names: string[]): string[] {
  const out: string[] = []
  for (const name of names) {
    const trimmed = name.trim()
    if (!trimmed || out.includes(trimmed)) continue
    out.push(trimmed)
  }
  return out
}

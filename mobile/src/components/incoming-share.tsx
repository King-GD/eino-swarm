import * as Dialog from "@radix-ui/react-dialog"
import { useEffect, useRef, useState } from "react"
import { ChoiceRail } from "./choice-rail"
import { Button } from "./ui/button"
import { Textarea } from "./ui/input"
import { installAndroidBack } from "@/lib/android-back"
import { remoteError } from "@/lib/client"
import { t } from "@/lib/i18n"
import { hostKey, incoming, initialDestination, rememberShare, shareProjects, startShare, type Borrow, type Share } from "@/lib/incoming-share"
import type { ProjectView } from "@/lib/rpc"
import { linkLabel, type SavedLink } from "@/lib/store"
import { useIncomingShare, useShareCatalog } from "@/lib/use-incoming-share"

type Props = {
  hosts: SavedLink[]
  active: string
  projects?: ProjectView[]
  borrow: Borrow
  onOpen: (pc: SavedLink, thread: string) => void
}

export function IncomingShare(props: Props) {
  const { item, next } = useIncomingShare()
  useShareCatalog(props.hosts, props.active, props.projects, props.borrow)
  const [deferred, setDeferred] = useState("")
  if (!item) return null
  if (props.hosts.length) return <ShareDialog key={item.id} {...props} item={item} next={next} />
  if (deferred === item.id) return null
  return <PairFirst item={item} later={() => setDeferred(item.id)} next={next} />
}

function PairFirst({ item, later, next }: { item: Share; later: () => void; next: () => void }) {
  const [error, setError] = useState(false)
  useEffect(() => installAndroidBack(() => { later(); return true }), [later])
  return <Dialog.Root open onOpenChange={later}>
    <Dialog.Portal>
      <Dialog.Overlay className="fixed inset-0 z-50 bg-foreground opacity-40" />
      <Dialog.Content aria-describedby={undefined} className="fixed inset-x-0 bottom-0 z-50 mx-auto max-w-lg rounded-t-2xl bg-background p-5 pb-[calc(env(safe-area-inset-bottom)+1.25rem)]">
        <Dialog.Title className="font-semibold">{t("share.pair")}</Dialog.Title>
        {error ? <p role="alert">{t("share.finishError")}</p> : null}
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="ghost" onClick={() => void incoming.finish({ id: item.id }).then(next).catch(() => setError(true))}>{t("share.discard")}</Button>
          <Button onClick={later}>{t("share.continue")}</Button>
        </div>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
}

function ShareDialog({ hosts, active, borrow, onOpen, item, next }: Props & { item: Share; next: () => void }) {
  const [text, setText] = useState(item.text)
  const [pick, setPick] = useState(() => initialDestination(item, hosts, active))
  const [list, setList] = useState<ProjectView[]>()
  const [error, setError] = useState("")
  const [retry, setRetry] = useState(0)
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState("")
  const [finished, setFinished] = useState(false)
  const lock = useRef(false)
  const pc = hosts.find(h => hostKey(h) === pick.host)
  const available = Boolean(pc)
  const current = useRef(pc)
  current.current = pc
  useEffect(() => {
    const target = current.current
    let stopped = false
    setList(undefined)
    setError("")
    if (target) void borrow(target).then(shareProjects).then(rows => {
      if (!stopped) setList(rows)
    }).catch(() => { if (!stopped) setError(t("compose.offline")) })
    return () => { stopped = true }
  }, [borrow, pick.host, available, retry])

  const missing = pick.project && list && !list.some(p => p.id === pick.project)
  const close = async (open = false) => {
    if (lock.current) return
    lock.current = true
    try {
      if (!finished) await incoming.finish({ id: item.id, destination: sent ? pick : undefined })
      next()
      if (open && pc && sent) onOpen(pc, sent)
    } catch { setError(t("share.finishError")) }
    finally { lock.current = false }
  }
  useEffect(() => installAndroidBack(() => { void close(); return true }))

  const send = async () => {
    if (!pc || lock.current || sent || !list || missing || !text.trim()) return
    lock.current = true
    setBusy(true)
    setError("")
    try {
      const r = await startShare(borrow, pc, pick.project, text)
      const thread = r.ok && r.threads?.[0]?.id
      if (!thread) {
        setError(r.code || r.error ? remoteError(r.error || r.code || "") : t("err.start"))
        return
      }
      setSent(thread)
      rememberShare(pick)
      try {
        await incoming.finish({ id: item.id, destination: pick })
        setFinished(true)
      } catch { setError(t("share.finishError")) }
    } catch (cause) {
      if (cause instanceof Error && cause.message === "missing") {
        setList(rows => rows?.filter(row => row.id !== pick.project))
      } else if (cause instanceof Error && cause.message === "unavailable") {
        setError(t("share.unavailable"))
      } else setError(t("share.failed"))
    }
    finally { lock.current = false; setBusy(false) }
  }

  return <Dialog.Root open onOpenChange={open => { if (!open) void close() }}>
    <Dialog.Portal>
      <Dialog.Overlay className="fixed inset-0 z-50 bg-foreground opacity-40" />
      <Dialog.Content aria-describedby={undefined} className="fixed inset-x-0 bottom-0 z-50 mx-auto flex max-h-[90%] max-w-lg flex-col gap-4 overflow-auto rounded-t-2xl bg-background p-5 pb-[calc(env(safe-area-inset-bottom)+1.25rem)]">
        <Dialog.Title className="text-lg font-semibold">{t(sent ? "share.sent" : "share.title")}</Dialog.Title>
        {sent ? <p>{pc && linkLabel(pc, hosts)} · {list?.find(p => p.id === pick.project)?.name ?? t("home.defaultProject")}</p> :
          <fieldset disabled={busy} className="flex min-w-0 flex-col gap-4">
            <ChoiceRail label={t("home.hosts")} choices={hosts.map(h => ({ id: hostKey(h), name: linkLabel(h, hosts) }))}
              value={pick.host} onChange={host => { if (host !== pick.host) { setList(undefined); setPick({ host, project: "" }) } }} />
            {pc && list ? <ChoiceRail label={t("home.project")} choices={[{ id: "", name: t("home.defaultProject") }, ...list]}
              value={pick.project} onChange={project => setPick({ ...pick, project })} /> :
              pc && !error ? <p role="status">{t("scan.connecting")}</p> : null}
            {!pc || missing ? <p role="alert">{t("share.reselect")}</p> : null}
            <Textarea className="min-h-32 text-base" aria-label={t("home.newMessage")} value={text} onChange={e => setText(e.target.value)} />
          </fieldset>}
        {error ? <div role="alert" className="text-sm text-destructive">{error}
          {!sent && pc ? <Button variant="ghost" disabled={busy} onClick={() => setRetry(n => n + 1)}>{t("scan.retry")}</Button> : null}
        </div> : null}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" disabled={busy} onClick={() => void close()}>{t(sent ? "home.close" : "share.discard")}</Button>
          {sent ? <Button disabled={!pc || busy} onClick={() => void close(true)}>{t("share.open")}</Button>
            : <Button disabled={!pc || !list || Boolean(missing) || busy || !text.trim()} onClick={() => void send()}>{t("thread.send")}</Button>}
        </div>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
}

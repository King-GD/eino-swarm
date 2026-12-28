import { MockHost, MockLink } from "./mock-link"
import type { SavedLink } from "./store"

// Independent PCs can finish the same thread ID while the phone stays on
// another inbox. The event represents work started by the desktop client.
export function mockPCLink(saved: SavedLink) {
  if (new URLSearchParams(location.search).get("history") !== "pc-unread") return new MockLink()
  const host = new MockHost()
  const link = new MockLink(host)
  link.path = saved.fingerprint === "lab" ? "relay" : "direct"
  const rpc = link.rpc.bind(link)
  link.rpc = async (...args) => ({ ...await rpc(...args), host: saved.label })
  link.announceDevice = async () => link.rpc({ op: "hello" })
  const finish = (event: Event) => {
    if ((event as CustomEvent).detail !== saved.fingerprint) return
    const thread = host.find("t-recent")!
    host.run(thread, thread.title)
  }
  window.addEventListener("mock.pc.run", finish)
  const close = link.close.bind(link)
  link.close = () => {
    window.removeEventListener("mock.pc.run", finish)
    host.stop()
    close()
  }
  return link
}

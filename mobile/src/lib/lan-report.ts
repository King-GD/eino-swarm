import { gatewayFetch } from "./gateway-fetch"

export async function reportLANFailure(hub: string, ticket: string, session: string, attempt: string, stage: string, reason: string): Promise<void> {
  const abort = new AbortController()
  const timer = window.setTimeout(() => abort.abort(), 3_000)
  try {
    const url = new URL(hub)
    const local = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname)
    if (url.username || url.password || url.search || url.hash || url.pathname !== "/" ||
        url.protocol !== "https:" && !(local && url.protocol === "http:")) return
    const response = await gatewayFetch(url.origin + "/pairlink/v1/lan-failure", {
      method: "POST", signal: abort.signal,
      headers: { Authorization: "Bearer " + ticket, "Content-Type": "application/json" },
      body: JSON.stringify({ side: "phone", session, attempt, stage, reason }),
    })
    await response.body?.cancel()
  } catch {
    return
  } finally {
    window.clearTimeout(timer)
  }
}

import { useEffect, useLayoutEffect, useRef, useState } from "react"

export function useCopyFeedback(write: (text: string) => Promise<boolean>, text: string, duration = 1200, streamingCode = false) {
  const previous = useRef(text)
  const attempt = useRef(0)
  const [state, setState] = useState<"idle" | "pending" | "copied" | "failed">("idle")

  // A streaming fence can change underneath the same focused button.
  useLayoutEffect(() => {
    // Let a successful receipt finish its timer on append, never a pending write.
    const appended = streamingCode && text.startsWith(previous.current)
    previous.current = text
    setState(old => appended && old === "copied" ? old : "idle")
    return () => { attempt.current++ }
  }, [text, streamingCode])

  useEffect(() => {
    if (state !== "copied") return
    const timer = setTimeout(() => setState("idle"), duration)
    return () => clearTimeout(timer)
  }, [state, duration])

  const copy = async () => {
    if (state === "pending") return
    const current = ++attempt.current
    setState("pending")
    const ok = await write(text)
    if (attempt.current === current) setState(ok ? "copied" : "failed")
  }
  return { copied: state === "copied", failed: state === "failed", pending: state === "pending", copy }
}

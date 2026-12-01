import { Play } from "lucide-react"
import { useCallback, useRef, useState } from "react"
import { Button } from "@/components/ui/button"

export function FilePreviewMedia({ kind, src, name, playLabel, errorMessage }: {
  kind: "audio" | "video"
  src: string
  name: string
  playLabel: string
  errorMessage: string
}) {
  const playerRef = useRef<HTMLMediaElement | null>(null)
  const [started, setStarted] = useState(false)
  const [failed, setFailed] = useState(false)
  const mountPlayer = useCallback((player: HTMLMediaElement | null) => {
    if (!player) return
    playerRef.current = player
    return () => {
      playerRef.current = null
      player.pause()
      player.removeAttribute("src")
      player.load()
    }
  }, [])

  if (failed) return <p role="alert" className="text-sm text-destructive">{errorMessage}</p>
  const attributes = {
    ref: mountPlayer,
    "aria-label": name,
    controls: started,
    preload: "none",
    onError: () => setFailed(true),
  }
  const play = () => {
    const player = playerRef.current
    if (!player) return
    player.src = src
    setStarted(true)
    void player.play().catch(() => {
      if (playerRef.current === player) setFailed(true)
    })
  }
  return <>
    {!started ? <Button type="button" variant="outline" className="self-start gap-2" onClick={play}>
      <Play aria-hidden="true" />{playLabel}
    </Button> : null}
    {kind === "video"
      ? <video {...attributes} playsInline className={started ? "block max-h-[65vh] w-full rounded bg-black" : "hidden"} />
      : <audio {...attributes} className={started ? "block w-full max-w-md shrink-0" : "hidden"} />}
  </>
}

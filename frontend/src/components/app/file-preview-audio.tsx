import { useState } from "react"

function stopPlaybackOnDetach(player: HTMLAudioElement | null) {
  if (player) return () => player.pause()
}

export function FilePreviewAudio({ src, name, errorMessage }: { src: string; name: string; errorMessage: string }) {
  const [failed, setFailed] = useState(false)
  if (failed) return <p role="alert" className="text-sm text-destructive">{errorMessage}</p>
  return <audio ref={stopPlaybackOnDetach} src={src} aria-label={name} controls preload="metadata"
    className="block w-full max-w-md shrink-0" onError={() => setFailed(true)} />
}

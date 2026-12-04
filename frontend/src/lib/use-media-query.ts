import { useEffect, useState } from "react"

/** Tracks a media query. `initial` covers the first render and environments
 *  without matchMedia; the effect then syncs to the real answer. */
export function useMediaQuery(query: string, initial: () => boolean): boolean {
  const [matches, setMatches] = useState(initial)
  useEffect(() => {
    if (!window.matchMedia) return
    const media = window.matchMedia(query)
    const changed = () => setMatches(media.matches)
    changed()
    media.addEventListener("change", changed)
    return () => media.removeEventListener("change", changed)
  }, [query])
  return matches
}

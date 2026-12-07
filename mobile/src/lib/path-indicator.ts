import type { PathKind } from "./path-plane"
import { PATH_DIRECT } from "./path-plane"

/** Visual chrome for the live pairlink path. Color still means liveness;
 *  the glyph is what distinguishes direct from relay at a glance. */
export type PathIndicatorKind = PathKind | "offline" | "reconnecting"

export function pathIndicatorKind(input: {
  path: string
  connected: boolean
  reconnecting?: boolean
}): PathIndicatorKind {
  if (input.reconnecting) return "reconnecting"
  if (!input.connected) return "offline"
  return input.path === PATH_DIRECT ? "direct" : "relay"
}

export function pathIndicatorTitleKey(kind: PathIndicatorKind):
  | "home.direct"
  | "home.relay"
  | "home.offline"
  | "home.reconnecting" {
  switch (kind) {
    case "direct":
      return "home.direct"
    case "reconnecting":
      return "home.reconnecting"
    case "offline":
      return "home.offline"
    default:
      return "home.relay"
  }
}

/** Lucide icon name chosen for the path chip. Kept as a string so tests do
 *  not import the icon set. */
export function pathIndicatorIcon(kind: PathIndicatorKind): "cable" | "cloud" | "cloud-off" | "refresh-cw" {
  switch (kind) {
    case "direct":
      return "cable"
    case "reconnecting":
      return "refresh-cw"
    case "offline":
      return "cloud-off"
    default:
      return "cloud"
  }
}

/** A live thought starts open; a finished one starts closed. `choice` is
 *  null until the reader clicks — after that the click wins, even while
 *  tokens are still arriving. When the reader is actively reading (scrolled
 *  up away from the live edge or hovering the body), auto-collapse waits
 *  instead of yanking the text away. */
export function thoughtExpanded(
  streaming: boolean,
  choice: boolean | null,
  reading = false,
): boolean {
  return choice ?? (streaming || reading)
}

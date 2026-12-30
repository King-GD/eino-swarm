import * as Dialog from "@radix-ui/react-dialog"
import { useRef, type ReactNode } from "react"
import { createPortal } from "react-dom"

export const SheetTitle = Dialog.Title

/** These sheets are mounted by phone navigation, without a Dialog.Trigger.
 * Android Back stays with the owning screen (including pending confirmations). */
export function Sheet({ children, onClose, className, ...props }: {
  children: ReactNode
  onClose: () => void
  className: string
  "aria-busy"?: boolean
  "aria-describedby"?: string
}) {
  const opener = useRef<HTMLElement | null>(null)
  return createPortal(
    <Dialog.Root open onOpenChange={open => { if (!open) onClose() }}>
      <div className="fixed inset-0 z-50 flex w-full min-w-0 max-w-full flex-col justify-end overflow-x-hidden">
        <Dialog.Overlay className="absolute inset-0 bg-foreground/40" />
        <Dialog.Content
          aria-describedby={undefined}
          {...props}
          className={className}
          onOpenAutoFocus={() => {
            opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            if (document.activeElement === document.body) opener.current?.focus({ preventScroll: true })
          }}
        >
          {children}
        </Dialog.Content>
      </div>
    </Dialog.Root>,
    document.body,
  )
}

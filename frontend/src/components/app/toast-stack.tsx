import { DismissableLayerBranch } from "@radix-ui/react-dismissable-layer"
import { AlertCircle, X } from "lucide-react"
import { createPortal } from "react-dom"

import { Button } from "@/components/ui/button"
import { useT } from "@/lib/use-t"
import { useToasts, type AppToast } from "@/store/toasts"

/** Portaled onto `document.body` so a toast clears an open Settings sheet.
 *  The sheet is a full-page dialog at z-50; painting inside React's root
 *  lets that overlay cover the error the human just caused. */
export function ToastStack() {
  const t = useT()
  const toasts = useToasts((s) => s.toasts)
  if (toasts.length === 0) return null

  return createPortal(
    <DismissableLayerBranch
      className="pointer-events-none toast-layer fixed inset-x-0 top-4 flex justify-center px-4"
      role="region"
      aria-live="polite"
      aria-label={t("toast.region")}
    >
      <div className="flex w-full max-w-lg flex-col gap-2 [@media(max-height:40rem)]:max-h-[calc(100dvh-2rem)] [@media(max-height:40rem)]:overflow-y-auto overscroll-contain">
        {toasts.map((toast) => (
          <ToastCard key={toast.id} toast={toast} />
        ))}
      </div>
    </DismissableLayerBranch>,
    document.body,
  )
}

function ToastCard({ toast }: { toast: AppToast }) {
  const t = useT()
  const dismiss = useToasts((s) => s.dismiss)
  return (
    <div
      role="alert"
      className="pointer-events-auto flex shrink-0 items-start gap-2 rounded-[var(--radius-surface,var(--radius-lg))] border border-[var(--toast-border,hsl(var(--destructive)/0.4))] bg-[var(--toast-bg,hsl(var(--popover)/0.95))] px-3 py-2 text-sm text-[var(--toast-ink,hsl(var(--destructive)))] shadow-lg backdrop-blur-md motion-safe:animate-rise-in"
    >
      <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden />
      <div className="min-w-0 flex-1">
        {toast.title ? (
          <p className="font-medium text-foreground">{toast.title}</p>
        ) : null}
        <p className="mt-0.5 max-h-24 overflow-y-auto whitespace-pre-wrap wrap-break-word">
          {toast.message}
        </p>
      </div>
      <Button
        type="button"
        size="icon-xs"
        variant="ghost"
        className="-mt-0.5 shrink-0 text-muted-foreground hover:text-foreground"
        aria-label={t("toast.dismiss")}
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => dismiss(toast.id)}
      >
        <X />
      </Button>
    </div>
  )
}

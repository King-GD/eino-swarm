import * as TooltipPrimitive from "@radix-ui/react-tooltip"
import * as React from "react"

import { useSurface } from "./surface"
import { cn } from "@/lib/cn"
import { glassSurface } from "../../lib/glass"

const TooltipProvider = TooltipPrimitive.Provider
const Tooltip = TooltipPrimitive.Root
const TooltipTrigger = TooltipPrimitive.Trigger

const glassTooltip = cn(
  glassSurface,
  "rounded-[var(--radius-tooltip,var(--radius-lg))]",
  "data-[state=open]:animate-in data-[state=open]:ease-out data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95",
  "data-[state=closed]:animate-out data-[state=closed]:ease-in data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95",
  "data-[side=top]:slide-in-from-bottom-1 data-[side=bottom]:slide-in-from-top-1 data-[side=left]:slide-in-from-right-1 data-[side=right]:slide-in-from-left-1",
)

const TooltipContent = React.forwardRef<
  React.ElementRef<typeof TooltipPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof TooltipPrimitive.Content> & {
    /** Bordered hints use an opaque popover surface and close immediately. */
    variant?: "default" | "bordered"
  }
>(({ className, sideOffset = 6, variant = "default", ...props }, ref) => (
  <TooltipPrimitive.Portal>
    <TooltipPrimitive.Content
      ref={ref}
      data-surface={useSurface()}
      sideOffset={sideOffset}
      className={cn(
        "z-50 max-w-[var(--tooltip-max-width,none)] overflow-hidden p-[var(--tooltip-pad,0.375rem_0.625rem)] text-[length:var(--tooltip-font-size,var(--text-xs))]",
        variant === "bordered"
          ? "rounded-none border border-popover-foreground bg-popover text-popover-foreground [box-shadow:none]"
          : glassTooltip,
        className,
      )}
      {...props}
    />
  </TooltipPrimitive.Portal>
))
TooltipContent.displayName = TooltipPrimitive.Content.displayName

export { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger }

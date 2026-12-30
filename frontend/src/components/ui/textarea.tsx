import * as React from "react"

import { fieldClassName } from "./input"
import { cn } from "@/lib/cn"

const Textarea = React.forwardRef<
  HTMLTextAreaElement,
  React.ComponentProps<"textarea">
>(({ className, ...props }, ref) => (
  <textarea
    className={cn(
      // Same chrome as Input. Without a border an empty box is just
      // leftover whitespace (New project's instruction, Memory notes).
      fieldClassName,
      "resize-none py-2",
      className,
    )}
    ref={ref}
    {...props}
  />
))
Textarea.displayName = "Textarea"

export { Textarea }

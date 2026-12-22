import { Brain, ChevronDown } from "lucide-react"
import { useRef } from "react"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { useT } from "@/lib/use-t"
import { switchingComposerPopup, useComposerPopup } from "@/lib/use-composer-popup"
import { thinkingLabel } from "./composer-widgets"

export function ThinkingPicker({ levels, value, unverified, unavailable, disabled, onChange, open, onOpenChange }: {
  levels: string[]
  value: string
  unverified: boolean
  unavailable: boolean
  disabled?: boolean
  onChange: (value: string) => void
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const t = useT()
  const trigger = useRef<HTMLButtonElement>(null)
  const place = useComposerPopup(open, trigger)
  const label = (level: string) => {
    if (!level) return t("composer.thinkingDefault")
    const name = thinkingLabel(level, t)
    return unverified && level === "none" ? t("composer.thinkingUnverified", { level: name }) : name
  }
  return (
    <DropdownMenu modal={false} open={open} onOpenChange={onOpenChange}>
      <DropdownMenuTrigger asChild>
        <Button ref={trigger} variant="ghost" className="composer-picker shrink-0" disabled={disabled} aria-label={t("composer.thinking")}>
          <Brain /><span>{unavailable ? t("composer.thinkingUnavailable", { level: label(value) }) : label(value)}</span><ChevronDown />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent data-composer-popup="thinking" align="start" side={place.side}
        onCloseAutoFocus={event => {
          if (switchingComposerPopup(trigger.current, "thinking")) event.preventDefault()
        }}
        sideOffset={place.sideOffset} collisionPadding={8} style={{ maxHeight: place.maxHeight }} loop>
        <DropdownMenuRadioGroup value={value} onValueChange={onChange}>
          {["", ...levels].map(level => (
            <DropdownMenuRadioItem key={level} value={level}>{label(level)}</DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

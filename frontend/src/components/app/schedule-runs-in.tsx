import { Check, ChevronDown } from "lucide-react"
import { useState } from "react"

import { settingsSelectTriggerClass } from "@/components/app/settings-field"
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import {
  RUNS_IN_NEW,
  pickerThreadLabel,
  pinnedPickerThreads,
  runsInThreadId,
  runsInThreadValue,
  unpinnedPickerGroups,
} from "@/lib/schedule-dest"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"
import { useProjects } from "@/store/projects"

export function ScheduleRunsInPicker({
  id,
  value,
  disabled,
  onChange,
}: {
  id: string
  value: string
  disabled?: boolean
  onChange: (value: string) => void
}) {
  const t = useT()
  const threads = useApp((s) => s.threads)
  const projects = useProjects((s) => s.projects)
  const [open, setOpen] = useState(false)
  const pinned = pinnedPickerThreads(threads)
  const groups = unpinnedPickerGroups(threads, projects)
  const untitled = t("sidebar.untitled")
  const selected = threads.find((row) => runsInThreadValue(row.id) === value)
  const label = runsInThreadId(value)
    ? pickerThreadLabel(selected ?? { title: "" }, untitled)
    : t("schedule.runsInNew")

  const pick = (next: string) => {
    onChange(next)
    setOpen(false)
  }

  return (
    <Popover open={open} onOpenChange={setOpen} modal>
      <PopoverTrigger
        id={id}
        type="button"
        aria-label={t("schedule.runsIn")}
        disabled={disabled}
        className={cn(settingsSelectTriggerClass, "inline-flex min-w-0 max-w-52 items-center justify-between gap-1")}
      >
        <span className="truncate">{label}</span>
        <ChevronDown className="size-3.5 shrink-0 opacity-60" />
      </PopoverTrigger>
      <PopoverContent aria-label={t("schedule.runsInSearch")} align="end" className="toast-layer! w-72 overflow-hidden">
      <Command
        label={t("schedule.runsInSearch")}
        className="h-auto **:[[cmdk-group-heading]]:px-2 **:[[cmdk-group-heading]]:py-1.5 **:[[cmdk-group-heading]]:text-[11px] **:[[cmdk-group-heading]]:font-medium **:[[cmdk-group-heading]]:text-muted-foreground"
      >
        <CommandInput
          placeholder={t("schedule.runsInSearch")}
          aria-label={t("schedule.runsInSearch")}
          className="h-8 py-2 text-xs"
          onKeyDown={(event) => {
            if (event.key === "Enter") event.preventDefault()
          }}
        />
        <CommandList className="max-h-64">
          <CommandEmpty>{t("schedule.runsInEmpty")}</CommandEmpty>
          <CommandGroup>
            <CommandItem value={t("schedule.runsInNew")} onSelect={() => pick(RUNS_IN_NEW)}>
              <Check className={cn("size-3.5", value === RUNS_IN_NEW ? "opacity-100" : "opacity-0")} />
              <span className="truncate">{t("schedule.runsInNew")}</span>
            </CommandItem>
          </CommandGroup>
          {pinned.length > 0 ? (
            <CommandGroup heading={t("schedule.runsInPinned")}>
              {pinned.map((row) => (
                <ThreadChoice
                  key={row.id}
                  id={row.id}
                  title={pickerThreadLabel(row, untitled)}
                  selected={value === runsInThreadValue(row.id)}
                  onSelect={() => pick(runsInThreadValue(row.id))}
                />
              ))}
            </CommandGroup>
          ) : null}
          {groups.map((g) => (
            <CommandGroup key={g.key || "none"} heading={g.label || undefined}>
              {g.threads.map((row) => (
                <ThreadChoice
                  key={row.id}
                  id={row.id}
                  title={pickerThreadLabel(row, untitled)}
                  selected={value === runsInThreadValue(row.id)}
                  onSelect={() => pick(runsInThreadValue(row.id))}
                />
              ))}
            </CommandGroup>
          ))}
        </CommandList>
      </Command>
      </PopoverContent>
    </Popover>
  )
}

function ThreadChoice({
  id,
  title,
  selected,
  onSelect,
}: {
  id: string
  title: string
  selected: boolean
  onSelect: () => void
}) {
  return (
    <CommandItem value={`${title} ${id}`} onSelect={onSelect}>
      <Check className={cn("size-3.5", selected ? "opacity-100" : "opacity-0")} />
      <span className="truncate">{title}</span>
    </CommandItem>
  )
}

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import type { MessageKey } from "@/lib/i18n"
import { useT } from "@/lib/use-t"

export type MemorySortOption<Key extends string> = readonly [Key, MessageKey]

export function MemoryOrder<Key extends string>({
  label, value, options, onChange,
}: {
  label: MessageKey
  value: Key
  options: ReadonlyArray<MemorySortOption<Key>>
  onChange: (value: Key) => void
}) {
  const t = useT()
  return (
    <Select value={value} onValueChange={(key) => {
      const selected = options.find(([option]) => option === key)
      if (selected) onChange(selected[0])
    }}>
      <SelectTrigger aria-label={t(label)} className="h-7 w-auto max-w-full shadow-none">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map(([key, text]) => <SelectItem key={key} value={key}>{t(text)}</SelectItem>)}
      </SelectContent>
    </Select>
  )
}

/** The catalog can carry an omitted or zero timestamp for historical content. */
export function memoryDate(iso?: string): Date | undefined {
  if (!iso || iso.startsWith("0001-01-01")) return undefined
  const value = Date.parse(iso)
  return Number.isFinite(value) ? new Date(value) : undefined
}

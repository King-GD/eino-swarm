import { useMemo } from "react"
import { isEasmResult, sectionLoading } from "../../../lib/easm/data"
import { easmText, EasmTextContext } from "../../../lib/easm/messages"
import { projectEasmResult } from "../../../lib/easm/model"
import { panelDefinitionCompatible } from "../../../task-panels/definition"
import { panelText } from "../../../task-panels/messages"
import type { NativeTaskPanelProps } from "../native-task-panels"
import { EasmPanel } from "./easm-panel"

export function EasmTaskPanel({ panel, visible, locale, sheet, headerAction }: NativeTaskPanelProps) {
  const compatible = useMemo(
    () => panelDefinitionCompatible(panel),
    [panel.definition, panel.plugin_id, panel.plugin_version],
  )
  const result = useMemo(() => isEasmResult(panel.state) ? projectEasmResult(panel.state) : undefined, [panel.state])
  if (!compatible || !result) return <>
    {headerAction && <div className="flex justify-end">{headerAction}</div>}
    <p role="alert" className="p-3 text-sm">{panelText(locale, compatible ? "invalidEasm" : "incompatible")}</p>
  </>
  return <div className="min-h-0 flex-1" data-testid="easm-task-panel" data-revision={panel.revision}>
    <EasmTextContext value={easmText(locale)}>
      <EasmPanel
        headerAction={headerAction}
        result={result}
        graphLoading={panel.source_status === "running"}
        cloudsLoading={sectionLoading(result, "clouds", panel.source_status)}
        heatLoading={sectionLoading(result, "heat", panel.source_status)}
        componentsLoading={sectionLoading(result, "components", panel.source_status)}
        visible={visible}
        sheet={sheet}
      />
    </EasmTextContext>
  </div>
}

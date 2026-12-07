import type { GraphCorrectionRequest, GraphCorrectionResult } from "../../../frontend/src/lib/graph/corrections"
import type { GraphTranslate } from "../../../frontend/src/lib/messages-graph"
import { t } from "./i18n"
import type { RemoteLink } from "./link"
import { OpGraphCorrect } from "./rpc"

export async function savePhoneGraphCorrection(
  link: RemoteLink, threadId: string, generation: number, request: GraphCorrectionRequest, signal: AbortSignal, translate: GraphTranslate,
): Promise<GraphCorrectionResult> {
  const reply = await link.rpc({
    op: OpGraphCorrect,
    thread_id: threadId,
    graph_owner: threadId,
    data_generation: generation,
    graph_correction: request,
  }, { signal, dropOnTimeout: false })
  const result = reply.graph_correction
  if (!signal.aborted && reply.ok && reply.thread_id === threadId && reply.data_generation === generation && result &&
      Number.isSafeInteger(result.revision) && result.revision > 0 && typeof result.link_id === "string" && result.link_id &&
      typeof result.link_version === "number" && Number.isSafeInteger(result.link_version) && result.link_version > 0) {
    return result
  }
  if (reply.code === "graph_conflict") throw new Error(translate("graph.correctionConflict"))
  if (reply.code === "graph_invalid" && reply.error) throw new Error(reply.error)
  throw new Error(t("workRecords.correctionUnavailable"))
}

export type InstructionProposal = { id: string; text: string; turn_id: string; created_at: string }
export type InstructionVersion = { revision: number; text: string; archived_at: string }
export type InstructionDecision = { revision: number } & (
  | { action: "approve" | "reject"; proposal_id: string }
  | { action: "restore"; restore: number }
)

export const instructionsEn = {
  "instructions.pending": "Review proposed instructions",
  "instructions.proposal": "Agent proposal · awaiting your approval",
  "instructions.approve": "Approve replacement",
  "instructions.reject": "Reject",
  "instructions.empty": "Empty instruction · all current text will be cleared",
  "instructions.history": "Version history",
  "instructions.restore": "Confirm restore",
  "instructions.archived": "Archived",
  "instructions.dirty": "Save or discard your edits before reviewing changes.",
  "instructions.error": "Could not read this version. Reopen the project to try again.",
  "instructions.conflict": "The instruction or proposal changed. Reopen the project to review the latest text.",
  "instructions.replace": "Replaces the current instruction and saves it in version history. Any pending proposal will be dismissed.",
}

export const instructionsZh: Record<keyof typeof instructionsEn, string> = {
  "instructions.pending": "待确认指令",
  "instructions.proposal": "智能体建议 · 待你确认",
  "instructions.approve": "确认采用",
  "instructions.reject": "拒绝",
  "instructions.empty": "内容为空，采用后将清空当前指令",
  "instructions.history": "历史版本",
  "instructions.restore": "确认回滚",
  "instructions.archived": "归档于",
  "instructions.dirty": "请先保存或撤销当前编辑，再处理指令变更。",
  "instructions.error": "无法读取该版本，请重新打开项目后重试。",
  "instructions.conflict": "指令或建议已变化，请重新打开项目核对最新内容。",
  "instructions.replace": "将替换当前指令，原文会保留在历史版本中。待确认的建议将一并移除。",
}

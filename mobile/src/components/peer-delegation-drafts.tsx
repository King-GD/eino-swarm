import { PeerDelegationProposals } from "../../../frontend/src/components/app/peer-delegation-proposals"
import { t } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { OpPeerApprove, OpPeerDrafts } from "@/lib/rpc"

export function PeerDelegationDrafts({ link, threadId, disabled, buttonClassName }: {
  link: RemoteLink
  threadId: string
  disabled?: boolean
  buttonClassName: string
}) {
  return <PeerDelegationProposals scope={link} threadId={threadId} disabled={disabled} buttonClassName={buttonClassName} t={t}
    load={async (after, signal) => {
      const reply = await link.rpc({ op: OpPeerDrafts, thread_id: threadId, peer_drafts_after: after }, { signal })
      if (!reply.ok) {
        throw new Error(reply.code === "unknown_op" ? t("peerDrafts.updatePC") : reply.error || t("peerDrafts.failed"))
      }
      return { drafts: reply.peer_drafts ?? [], next: reply.peer_drafts_next }
    }}
    send={async (id, signal) => {
      const reply = await link.rpc({
        op: OpPeerApprove, thread_id: threadId, peer_draft_id: id, peer_confirmed: true,
      }, { signal })
      if (!reply.ok || reply.peer_draft_id !== id || !reply.peer_receipt?.id) {
        throw new Error(reply.error || t("peerDrafts.failed"))
      }
    }} />
}

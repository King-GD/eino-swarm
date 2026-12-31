#!/usr/bin/env python3
"""Model-check the engine's ordering protocols with TLC.

    python3 tools/model_check.py [--fetch] [--jobs {1,2}] [--jar PATH] [--out DIR] [CASE ...]

Each model under models/ states one protocol: models/lifecycle/EngineLifecycle.tla
(C-027 handoff, Stop, parked workers, C-001 idle exit and shell presence),
models/lifecycle/ProjectMoveAdmission.tla (C-037 live project ownership),
models/stream/EventStream.tla (C-003 stored order, slow readers, catch-up,
rewind and restart), and models/scheduling/ScheduleAuthorization.tla (C-009 /
C-012 human cancellation, durable waiting authority and manager mutations).
models/generation/ModelGenerationRecovery.tla checks same-Registry capped generation
recovery, asynchronous AfterModel history ownership and one durable retry.
models/generation/AskPublicationBoundary.tla checks clean-EOF publication across
late owner cancellation and the actual Ask tool context identity.
models/scheduling/WakeConsentTimeline.tla checks multiple original human
decisions, asynchronous classification and exact-ID cancellation deduplication.
models/scheduling/WakePolicyBackfill.tla checks bounded calls, same-turn
classification progress and the atomic schedule-write recheck (C-009 / C-012).
models/scheduling/ScheduleAnswerAdmission.tla checks external observations,
mixed local claims and current evidence at answer publication (C-012).
models/stream/ManagerCommentary.tla checks the order and privacy of admitted
manager commentary before it enters the event stream.
models/account/LiveCall.tla checks device and model scope, capture consent,
revocation during an OS picker and interrupted playback (C-067).
models/account/ConversationShare.tla checks explicit consent, snapshot and account
binding, one submission per decision and anonymous read authority (C-066).
models/account/DeviceLogin.tla checks validated public-link publication, manual
authorization, explicit browser launch intent, terminal link clearing and required human approval.
models/release/LinuxRelease.tla checks both Linux architecture targets, name/machine
agreement, exact runtime evidence for new uploads and immutable public bytes.
models/account/AccountCatalog.tla checks that a published account catalog
belongs to the current credential (C-040).
models/account/DefaultSourceChoice.tla checks that the Settings default badge
is the source a new conversation starts on, that a ready server catalog
is a selectable row, and that official presentation starts on the server
without listing own providers (C-040, C-046).
models/provider/RouteRecovery.tla checks that confirmed route refusals stop
after a consecutive cap instead of waiting forever or buying model retries (C-029).
models/desktop/RendererRecovery.tla checks that a flat visible body is not
healthy paint, an unknown capture does not become a blank frame, and the one
reload precedes a bounded successor only in the foreground (C-034).
models/skills/InstalledSkills.tla checks project-scoped skill publication,
lookup, removal and separation from learned memory.
models/sidechat/SideChat.tla checks that side-chat replies stay within their
request owner, survive hide and reopen, and never write to or take control of
the main task.
models/sidechat/MobileSideChat.tla checks sealed link ownership, cancel and
reconnect fencing, and publication of completed exchanges on the phone.
models/backup/DataBackup.tla checks that a restore waits until the data
directory is idle, a backup may proceed only by omitting work that stays
running, a failed full restore rolls back, and a project restore cannot take
another project's identity (C-044).
models/mobile/IOSStartupPrompt.tla checks that iOS binds static cookie and HTTP
flags before the page starts, and that the old synchronous startup prompt can
stay unanswered (C-045).
models/mobile/SpeechCapture.tla checks final capture bytes, compatible ASR
containers, converted byte limits and cancellation (C-048).
models/mobile/SpeechPlayback.tla checks paired ownership across catalog refresh,
ordered segment draining, complete playback and real authority revocation (C-048).
Both speech models check eventual settlement under explicitly fair progress.
models/mobile/DirectResponsesHistory.tla checks the phone's Responses input
types and preservation of the previous reply on follow-up (C-013).
models/mobile/PairlinkLAN.tla checks one authorized data path, a fenced
fallback, and the treatment of an unconfirmed write (C-006).
models/provider/ResponsesTransport.tla checks that SSE heartbeat bytes neither
fail a model response nor leave a stale idle callback authorized to close it.
models/provider/ChatHeartbeat.tla checks the Chat SDK's heartbeat admission
boundary and distinguishes transport activity from decoded model progress.
models/lifecycle/WorkerCollectionView.tla checks that a live collection pause
stays actionable when the transcript flag is idle, and that a decline is
closing rather than the idle stopped sentence while the turn is still running.
models/lifecycle/WorkerCollectionAdmission.tla checks that an automatic resume
withdraws its waiter before releasing the runtime lock, a later decline is not
stored, and a durable Stop still blocks that resume.
models/lifecycle/GoalFinalWorkerWait.tla checks that the last automatic goal
continuation can wait for another running generation without asking the human
or sticking when that generation finishes. An ordinary turn still has one
automatic wait. FreezeAfterOneWake restores spending that wait on the goal.
models/swarm/ConcurrencyCap.tla checks that one task's running sub-agents stay
within the live cap when lowered, and invalid Settings saves are refused (C-009).
models/mobile/PhoneRoster.tla checks that a watchdog finish leaves that run
failed on the phone: a parent error does not retire a live peer, a retain
receipt does not revive the dead run, the running count stays one row per
worker, and the history cursor does not follow the sidecar (C-006, C-019).
Every case sets its model's switch constants and states
the expected outcome: the current design must pass every safety invariant;
each historical or seeded behaviour must break the named invariant (checked
alone with TypeOK, so the reported invariant does not depend on which
counterexample TLC's workers reach first); each reachability witness must be
violated so that a passing invariant cannot be vacuous. A case whose outcome
differs fails the run.

TLC is tla2tools.jar, found through --jar, $TLA2TOOLS_JAR or the user cache.
--fetch downloads the pinned release into that cache and checks its SHA-256;
nothing is downloaded without it. Each case runs in its own directory under
--out (a fresh temporary directory by default), which keeps its config, TLC
output and any counterexample trace.
"""

from __future__ import annotations

import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import os
import re
import shutil
import subprocess
import sys
import tempfile
import urllib.request
from model_check_provider_admission import provider_admission_cases
from dataclasses import dataclass, field
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

TLA_VERSION = "v1.7.4"
TLA_URL = f"https://github.com/tlaplus/tlaplus/releases/download/{TLA_VERSION}/tla2tools.jar"
TLA_SHA256 = "936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88"
CACHE_JAR = Path.home() / ".cache" / "tlaplus" / TLA_VERSION / "tla2tools.jar"


@dataclass(frozen=True)
class Model:
    name: str
    spec: Path
    switches: tuple[str, ...]
    safety: tuple[str, ...]
    # Bounds that keep the state space finite.
    constants: tuple[tuple[str, int | str], ...]
    properties: tuple[str, ...] = ()
    progress_spec: str = "Spec"


MODELS = {
    m.name: m
    for m in (
        Model("profile-admission", ROOT / "models/account/ProfileAdmission.tla",
              ("LastWins", "RepairBytes", "TrustWindow", "KeepPrevious", "Vendor", "TraceBody",
               "IgnoreEmpty", "IgnoreLocal", "IgnoreList", "RestrictedMCP", "LocalLeak"),
              ("TypeOK", "Admission", "Identity", "Private", "Personal", "Intersection", "Isolation"), ()),
        Model("history-admission", ROOT / "models/knowledge/HistoryAdmission.tla",
              ("IgnoreReceipt", "TrustRewrite", "StaleScope", "GlobalFallback", "AdmitWrite", "PrivateRoot",
               "WrongOwner", "CrossProject", "ClipRow", "LoseText", "OverBudget", "InferReport"),
              ("TypeOK", "Authorized", "Ownership", "Readonly", "Public", "Scoped", "Whole", "Budget", "Explicit"), ()),
        Model("history-receipt", ROOT / "models/knowledge/HistoryReceipt.tla",
              ("SkipCheck", "TrustInsert", "LoseOwner", "ForgetMode", "LateRead",
               "EraseStart", "KeepInvalid", "CommitCancelled", "PublishFailed"),
              ("TypeOK", "Atomic", "Confirmed", "Published", "Stopped"), ()),
        Model("live-call", ROOT / "models/account/LiveCall.tla",
              ("ReuseScope", "SkipConsent", "LateGrant", "KeepMedia", "IgnoreBarge"),
              ("TypeOK", "Scoped", "Consented", "Stopped", "Interrupted"), ()),
        Model("conversation-share", ROOT / "models/account/ConversationShare.tla",
              ("Implicit", "AcceptNull", "ReuseRevision", "SwitchOwner", "SendAll",
               "Replay", "AcceptID", "ReadRetired", "DropValid"),
              ("TypeOK", "Explicit", "Unambiguous", "Fresh", "SameAccount", "SelectedOnly",
               "Once", "ExactKey", "Active", "Available"), ()),
        Model("backup-download", ROOT / "models/backup/BackupDownload.tla",
              ("OnRefusal", "SuccessOnly", "EarlyRelease", "SuccessOnError", "WrongArchive", "RetryClick"),
              ("TypeOK", "Available", "Held", "Released", "Truthful", "Selected", "Single"), ()),
        Model("keyword-repair", ROOT / "models/knowledge/KeywordRepair.tla",
              ("LosePending", "EmptyOnly", "TrustTable", "HalfInstall", "IgnoreSkip",
               "IgnoreRewrite", "PartialCommit", "ShowStale", "RebuildShort", "StaleSnapshot"),
              ("TypeOK", "Hooked", "RollbackDDL", "Complete", "RollbackDoc", "Fresh", "Selective"), ()),
        Model("local-origin", ROOT / "models/desktop/LocalOrigin.tla",
              ("EmptyHostLocal", "IgnoreMode", "DesktopOverride", "FirstOnly", "HostOnly",
               "IgnoreScheme", "MatchForeign", "RemoteUpgrade", "BlockLocal", "PreferConfig"),
              ("TypeOK", "PrivateBind", "Shell", "ExactOrigin", "RawTerminal", "Working"), ()),
        Model("composer-focus", ROOT / "models/mobile/ComposerFocus.tla",
              ("MainOnly", "DoublePan", "LockZoom", "ReleaseForeign", "KeepOutside",
               "DropOnBlur", "FocusMain", "OpenCancelled"),
              ("TypeOK", "Reachable", "UserZoom", "Trigger", "Discard", "NoOpen", "ReturnToEditor"), ()),
        Model("task-notice", ROOT / "models/stream/TaskNotice.tla",
              ("FoldPeer", "QuietPC", "QuietPhone", "GuessFromText", "Duplicate", "ShowQuiet"),
              ("TypeOK", "AlwaysShown", "OnlyPeer", "NoNoise", "Once"), ()),
        Model("task-inbox", ROOT / "models/stream/TaskInbox.tla",
              ("StaleSource", "StaleTarget", "SkipVerify", "FakeReceipt", "NotifyOld",
               "AsHuman", "SplitRead", "IgnoreCursor", "Regress", "DropValid"),
              ("TypeOK", "Sender", "Destination", "Original", "Durable", "Manager", "Advisory",
               "Cut", "Confirmed", "Forward", "Usable"), ()),
        Model("peer-snapshot", ROOT / "models/media/PeerSnapshot.tla",
              ("AllowInbox", "FollowRoot", "IgnoreDevice", "AfterClose", "TrustSize", "SkipRange",
               "RemoveReplacement", "RejectGood"),
              ("TypeOK", "AllowedScope", "Directory", "Owner", "Live", "Original",
               "Bounded", "Preserve", "Available"), ()),
        Model("trace-projection", ROOT / "models/knowledge/TraceProjection.tla",
              ("RawCLI", "RawPhone", "RawHTTP", "ClipFirst", "RewriteStore", "LoseText",
               "MixOwner", "SplitSnapshot", "InventGeneration", "DropGeneration", "HideFailure"),
              ("TypeOK", "Private", "Original", "Ordinary", "Scoped", "Snapshot", "Attribution", "Failure"), ()),
        Model("vision-labels", ROOT / "models/media/VisionLabels.tla",
              ("DropGeneric", "ForcePNG", "TrustSuffix", "Reclassify"),
              ("TypeOK", "Explicit", "Inferred", "Stable"), ()),
        Model("upload-publication", ROOT / "models/media/UploadPublication.tla",
              ("FollowLink", "ReplaceEntry", "TrimName", "SkipReadback", "IgnoreCopy", "IgnoreStore",
               "LeakFile", "DeleteOther", "BlockSuccess"),
              ("TypeOK", "Inside", "Preserved", "Identity", "Receipt", "Cleanup", "Published"), ()),
        Model("staged-input", ROOT / "models/media/StagedInput.tla",
              ("EarlyDrop", "Concurrent", "DropOther", "KeepClaim", "SkipDestination", "SkipShape"),
              ("TypeOK", "Retryable", "Exclusive", "Unrelated", "Released", "Admitted"), ()),
        Model("vision-input", ROOT / "models/media/VisionInput.tla",
              ("MagicOnly", "IgnoreLabel", "IgnoreSwap", "ConsumeBad", "Rewrite", "ReuseID",
               "LoseCaption", "PublishEarly", "BlockGood", "FollowParent"),
              ("TypeOK", "Decoded", "NoPartial", "PerSend", "PrivateTree", "Original", "KeepOwners", "KeepCaption", "Available"), ()),
        Model("image-recovery", ROOT / "models/media/ImageRecovery.tla",
              ("TrustStage", "TrustRef", "IgnoreCall", "Replay", "IgnoreDigest", "AssumeLegacy", "RejectLegacy", "FollowLink", "LatestOnly"),
              ("TypeOK", "NoReplay", "Bound", "Present", "Original", "Available"), ()),
        Model("legacy-deletion", ROOT / "models/backup/LegacyDeletion.tla",
              ("TrustWrite", "IgnoreLookup", "LoseRollback", "WrongOwner", "TrustOwner"),
              ("TypeOK", "Known", "Clean", "Atomic", "Unrelated"), ()),
        Model("legacy-omission", ROOT / "models/backup/LegacyOmission.tla",
              ("ScopeOnly", "TrustDelete", "DropOthers", "EditSource", "PublishOnError"),
              ("TypeOK", "SourceUntouched", "Filtered", "NoLeak", "ErrorStops", "Kept"), ()),
        Model("work-disclosure", ROOT / "models/desktop/WorkDisclosure.tla",
              ("CountHidden", "FindHidden", "MissFailure", "LoseChoice", "HideAction"),
              ("TypeOK", "CorrectCount", "ReachableHit", "FailureMarked", "PreserveChoice", "HumanReachable"), ()),
        Model("inbox-intent", ROOT / "models/mobile/InboxIntent.tla",
              ("ForgetBack", "ForgetSwitch", "ResetOnRetry", "DropDetail"),
              ("TypeOK", "BackStays", "SwitchStays", "KeepsDetail"), ()),
        Model("back-dispatch", ROOT / "models/mobile/BackDispatch.tla",
              ("RestoreRemoved", "PopTwice", "TrustUnknown", "AcceptExpired", "CacheStart"),
              ("TypeOK", "OnlyVisible", "OneLayer", "ExplicitRoot", "OwnRequest", "CurrentLayer"), ()),
        Model("task-binding", ROOT / "models/knowledge/TaskBinding.tla",
              ("FollowCreate", "FollowRead", "FollowDelete", "DeleteMoved", "DeleteExternal"),
              ("TypeOK", "NoRedirectedCreate", "NoRedirectedRead", "NoRedirectedDelete",
               "MovedSurvives", "ExternalSurvives"), ()),
        Model("fence-source", ROOT / "models/mobile/FenceSource.tla",
              ("TrustTokens", "CopyPaint", "OldReceipt", "OldExpiry"),
              ("TypeOK", "ExactSource", "ClickSnapshot", "CurrentReceipt", "FullInterval"), ()),
        Model("file-transfer", ROOT / "models/mobile/FileTransfer.tla",
              ("IgnoreRevision", "IgnoreRoot", "AcceptGap", "PublishLate", "KeepPaging"),
              ("TypeOK", "SameRevision", "SameRoot", "Contiguous", "NoLateDelivery", "NoMorePages"), ()),
        Model("memory-move", ROOT / "models/knowledge/MemoryMove.tla",
              ("FollowAlias", "ReuseTemp", "SkipCoverage", "DeleteFirst", "HidePartial"),
              ("TypeOK", "Preserved", "ExactText", "NoTempReuse", "PartialVisible"), ()),
        Model("project-edit", ROOT / "models/desktop/ProjectEdit.tla",
              ("TrimPath", "CommitFirst", "Resend", "LateReply"),
              ("TypeOK", "ExactSelection", "PrepareFirst", "KeepConcurrent", "OwnReply"), ()),
        Model("project-description", ROOT / "models/knowledge/ProjectDescription.tla",
              ("LooseArgs", "AnyOrigin", "IgnoreOwner", "BlindWrite", "SilentWrite", "SkipConsent", "SkipArchive"),
              ("TypeOK", "ExactArgs", "HumanOnly", "StillOwned", "NoLostEdit", "SidebarFresh", "Confirmed", "RollbackAvailable"), ()),
        Model("selection-translation", ROOT / "models/mobile/SelectionTranslation.tla",
              ("RetainPanel", "IgnoreCancel", "CancelAny", "PublishClosed", "ShowLate"),
              ("TypeOK", "FreshPanel", "MatchingWins", "UnrelatedSafe", "ClosedSilent"), ()),
        Model("quoted-payload", ROOT / "models/desktop/QuotedPayload.tla",
              ("ScanInside", "CollapseEscape", "AcceptPartial", "NoteBeforeQuote"),
              ("TypeOK", "OnlyOuter", "LiteralIntact", "PlainIntact", "NoteFollowsQuote"), ()),
        Model("composer-prediction", ROOT / "models/desktop/ComposerPrediction.tla",
              ("TrimInput", "IgnoreContext", "SkipReset", "AcceptOld", "AutoSend"),
              ("TypeOK", "OnlyCurrent", "PreservesInput", "InsertOnly"), ()),
        Model("composer-draft", ROOT / "models/desktop/ComposerDraft.tla",
              ("KeepMarker", "BlindRetry", "EarlyClear", "ReplaySend", "LateReceipt", "KeepClearing",
               "DropRefusedScope", "IgnoreStoredScope", "ResetOnEdit"),
              ("TypeOK", "RetryEditable", "RetryFenced", "ClearAfterAck", "NoDuplicate", "PreserveEdit", "UnlockEdit", "NoWiderRetry"), ()),
        Model("inbox-completion", ROOT / "models/mobile/InboxCompletion.tla",
              ("BlindPage", "DropReadFence", "IgnoreReset", "PinCurrent"),
              ("TypeOK", "KeepsNewer", "ReadStaysRead", "ResetFencesPage", "AcceptsLater"), ()),
        Model("speech-dispatch", ROOT / "models/speech/SpeechEventDispatch.tla",
              ("CheckOnlyOnRead", "DelayFinalCR", "CountSplitLF"),
              ("TypeOK", "NoLateDispatch", "CompleteAtEnd", "NoPrematureDone"), ()),
        Model("streaming-playback", ROOT / "models/speech/StreamingPlayback.tla",
              ("BufferUntilEOF", "UnboundedQueue", "ReleaseAtHeaders", "IgnoreCancellation",
               "IgnoreRevocation", "KeepQueuedOnStop", "AcceptLateChunk", "ReleaseWatchAtEOF",
               "LosePlayedFrame", "FinishEarly"),
              ("TypeOK", "QueueBounded", "FirstChunkStartsBeforeEOF", "SourceOwnsLease",
               "PlaybackOwnsQueue", "TailRetainsAuthority", "TailRevocationClearsQueue",
               "CancelledClosesSource", "RevokedClosesSource", "TerminalQueueIsEmpty",
               "FrameConservation", "FinishedAfterDrain"),
              (("Frames", 6), ("QueueLimit", 4)), ("EventuallySettled",), "ProgressSpec"),
        Model("schedule-fire-admission", ROOT / "models" / "scheduling" / "ScheduleFireAdmission.tla",
              ("StaleClaim", "StaleSkip", "SplitClaim", "SplitSkip", "IgnoreLimit", "IgnoreDeadline"),
              ("TypeOK", "ClaimOwnsObservedSchedule", "SkipOwnsObservedSchedule",
               "NoClaimOnFailedAdvance", "NoAdvanceOnFailedSkipReceipt", "RespectsRunLimit", "RespectsDeadline"), ()),
        Model("one-shot-busy-boundary", ROOT / "models" / "scheduling" / "OneShotBusyBoundary.tla",
              ("ConsumeOnClaim", "RearmAfterCancel", "RearmOverCapacity", "KeepClaimOnRestart"),
              ("TypeOK", "BusyDoesNotConsumeOneShot", "CancellationSurvivesBusy", "WithinScheduleCapacity",
               "RestartReleasesUnbound"), ()),
        Model("human-continue-target", ROOT / "models" / "lifecycle" / "HumanContinueTarget.tla",
              ("IgnoreTurn", "IgnorePause", "IgnoreStop"),
              ("TypeOK", "DecisionMatchesTurn", "DecisionMatchesPause", "StopPrecedesDecision"), ()),
        Model("idle-work-admission", ROOT / "models" / "lifecycle" / "IdleWorkAdmission.tla",
              ("IgnorePreparingAdmission", "IgnoreAdmissionEpoch", "IgnoreRestoreEpoch",
               "IgnoreFinalizingTurn", "AdmitAfterIdle"),
              ("TypeOK", "PreparedWorkKeepsEngine", "NewTurnInvalidatesIdleSample",
               "TerminalWritesKeepEngine", "IdleClosesWorkAdmission"), ()),
        Model("client-turn-progress", ROOT / "models" / "stream" / "ClientTurnProgress.tla",
              ("AckClearsFreshPause", "AckRevivesRewoundTurn", "HistoricalWatchOverwritesCurrent", "AckRevivesTerminal",
               "WorkerOvertakesManagerTerminal", "HistoricalSameTurnOverwritesRetry"),
              ("TypeOK", "NewPauseRemainsActionable", "RetryDoesNotReviveRewoundTurn",
               "RetryReceiptDoesNotUndoTerminal", "HistoricalWatchPreservesCurrent",
               "WorkerDoesNotOutrankManagerTerminal", "OlderAttemptKeepsRetryRunning"), ()),
        Model("visible-history", ROOT / "models" / "stream" / "VisibleHistory.tla",
              ("UseVisibleCursor", "SkipOlderMessage", "KeepRewoundWork"),
              ("TypeOK", "NoDeferredReplay", "PreviousMessageReached", "WorkStillStored"), ()),
        Model("ask-answer", ROOT / "models" / "generation" / "AskAnswerAdmission.tla",
              ("AllowSecondAnswer", "IgnoreCapturedTurn", "AckClearsVisiblePause", "AdmitAfterFailedReadiness"),
              ("TypeOK", "OneAcceptedAnswer", "AnswerOwnsTurn", "VisiblePauseFollowsTurnEvents", "FirstAnswerSurvivesHandoff",
               "FailedReadinessRefusesAnswer"), ()),
        Model("ask-batch", ROOT / "models" / "generation" / "AskBatchAdmission.tla",
              ("AdmitEveryValidCall", "IncludeSettledRawCallOnRestore"),
              ("TypeOK", "EveryWaiterOwnsAnswerSlot", "OnlyOneQuestionPublished"), ()),
        Model("continue-pause", ROOT / "models" / "lifecycle" / "ContinuePauseAdmission.tla",
              ("ReopenDrainedWaiter",), ("TypeOK", "OnlyOneDecision", "CheckpointKeepsHumanDecision"), ()),
        Model("plan-mode-admission", ROOT / "models" / "lifecycle" / "PlanModeAdmission.tla",
              ("AdmitStaleSurface", "ClearBeforeClaim", "RollBackOverNewPlan", "WriteDraftAfterImplementation",
               "DelayedImplementationMarker"),
              ("TypeOK", "RunningUsesCommittedMode", "ImplementUsesAcceptedPlan", "NoTentativeMode",
               "FailedStartKeepsCurrentPlan", "RestoredImplementationKeepsItsIdentity"), ()),
        Model("rewrite-admission", ROOT / "models" / "stream" / "RewriteAdmission.tla",
              ("CutBeforePreparation", "CommitWithoutReplacement", "DispatchEditCommand", "PublishAfterHistoryRead",
               "ReplaceDespiteModeChange"),
              ("TypeOK", "CutHasReplacement", "EditDoesNotDispatchCommand", "AcceptedFailureShowsInput",
               "ReplacementMatchesMode"), ()),
        Model("rewind-projection", ROOT / "models" / "stream" / "RewindProjection.tla",
              ("IgnoreOwnedRows", "ForgetOwnedRowsOnPage", "CutContiguousPrefix", "PaintBufferedRemovedDelta", "IgnoreTurnRailBounds"),
              ("TypeOK", "OwnedRowsStayHidden", "RetainedInterleavingStaysVisible", "RemovedDeltaStaysHidden", "TurnRailOmitsRemovedTurns"), ()),
        Model("rewind-parked", ROOT / "models" / "lifecycle" / "RewindParkedOwnership.tla",
              ("DetachBeforeCommit", "KeepRemovedRegistry", "DetachRetainedRegistry", "MoveDuringEdit"),
              ("TypeOK", "FailedCutKeepsOwner", "DeletedOwnerCannotRun", "SurvivingOwnerCanContinue", "ProjectStableThroughClaim"), ()),
        Model("phone-watch-replay", ROOT / "models" / "stream" / "PhoneWatchReplay.tla",
              ("ReadyOverwritesLive", "DiscardPushStatus", "ReconnectFromTail", "MergeTruncatedReplay", "ReplayBufferedDeltasLast",
               "AcceptOlderFollowupSnapshot"),
              ("TypeOK", "NewerCompletionWins", "NewerTurnIdentityWins", "DeletedInputStaysHidden", "DeletedFragmentStaysHidden",
               "CurrentFollowupSnapshotWins"), ()),
        Model("queued-turn-admission", ROOT / "models" / "lifecycle" / "QueuedTurnAdmission.tla",
              ("SplitQueueCommit", "IgnoreSuccessor", "EagerOrdinaryWrite", "EagerHistoryReportWrite"),
              ("TypeOK", "ReplacementRetainsInput", "FailedStartLeavesNoTurn", "StopKeepsQueue",
               "BusyDraftStaysOutOfHistory", "BusyReportStaysOutOfHistory", "RefusedReportLeavesNoTurn"), ()),
        Model("continuation-admission", ROOT / "models" / "lifecycle" / "ContinuationAdmission.tla",
              ("SplitContinuation", "EagerGoalReceipt"),
              ("TypeOK", "FailedStartLeavesNoTurn", "RestoreRequiresCommittedInput", "GoalReceiptRequiresAdmission",
               "FailedScheduleRetainsReceipt"), ()),
        Model("task-panel", ROOT / "models" / "panels" / "TaskPanel.tla",
              ("IgnoreOwner", "DeliverBeforeCommit", "ApplyDuplicate", "IgnoreBaseRevision", "IgnoreOperationDigest", "CleanupOtherOwner", "SkipRecovery", "SeparatePanelConnection"),
              ("TypeOK", "CommittedBeforeDelivery", "OwnerRequired", "Idempotent", "BaseRevisionRequired", "OperationBodyStable", "CleanupKeepsOwner", "NoOrphanAfterRestore", "SaveConnectionAvailable"), ()),
        Model("panel-instance", ROOT / "models" / "panels" / "PanelInstance.tla",
              ("ShowInitial", "IgnoreClose", "StopTurnOnClose"),
              ("TypeOK", "VisibilityRequiresEvidence", "ClosedStaysHidden", "TaskUnaffected"), ()),
        Model("panel-close-ordering", ROOT / "models" / "panels" / "PanelCloseOrdering.tla",
              ("CancelBeforeCommit", "AckBeforeCancel", "CancelSibling", "AcceptLateWrite",
               "CloseWithoutDeletion", "ForgetCloseOnRestart", "AcceptForeignClose"),
              ("TypeOK", "FailedCloseDoesNotCancel", "CloseRecordsDeletion", "CloseCancelsOnlyOwner",
               "AckAfterCancellation", "NoLatePublication", "CloseSurvivesRestart", "ForeignDoesNotClose"), ()),
        Model("panel-close-delivery", ROOT / "models" / "panels" / "PanelCloseDelivery.tla",
              ("IgnoreCloseAck", "ApplyOldPayload", "ApplyOldAck"),
              ("TypeOK", "AckHidesCurrentInstance", "OldPayloadCannotRevive", "OldAckCannotAffectCurrentVisit"), ()),
        Model("panel-ownership", ROOT / "models" / "panels" / "PanelOwnership.tla",
              ("StealRunningSource", "AbortAllRecovery"),
              ("TypeOK", "RunningOwnerKept", "HealthyThreadsRecover"), ()),
        Model("panel-frame", ROOT / "models" / "panels" / "PanelFrameDelivery.tla",
              ("ForgetHiddenResync", "AckBeforeApply", "ExecuteIncompatible", "SilentTimeout"),
              ("TypeOK", "AcknowledgedWasApplied", "RecoveryRemainsSendable", "OnlyCompatibleExecutes", "FailureIsVisible"), ()),
        Model("panel-projection", ROOT / "models" / "panels" / "PanelProjection.tla",
              ("RejectStaleCursor", "ForgetDelete", "OverwriteNewer", "IgnoreVisit", "KeepCoveredObservation"),
              ("TypeOK", "EligibleSnapshotAdmitted", "DeletedNeverResurrects", "NewerRevisionRetained", "PreviousVisitIgnored", "CoveredAbsenceSettles"), ()),
        Model("panel-producer", ROOT / "models" / "panels" / "PanelProducer.tla",
              ("DropObservedResult", "FinishBeforeJoin", "NonCanonicalIdentity"),
              ("TypeOK", "RequestsAtMostOnce", "ObservedResultsRetained", "ReturnWaitsForJoin", "ReturnedObservationsApplied"), ()),
        Model("mobile-panel", ROOT / "models" / "panels" / "MobileTaskPanel.tla",
              ("MixTransferRevision", "AcceptLateVisit", "ApplyPartialBody", "CloseOtherTransfer", "UsePanelCursorForChat", "RefreshCancelsTransfer"),
              ("TypeOK", "FrozenTransferRevision", "CurrentVisitOwnsApply", "CompleteBodyBeforeApply", "ValidatedBodyBeforeApply", "OldCloseKeepsSuccessor", "PanelCursorKeepsChatSeq", "ManifestKeepsActiveTransfer"), ()),
        Model("inspector-registry", ROOT / "models" / "panels" / "InspectorRegistry.tla",
              ("BorrowSidebarProject", "IgnoreThreadScope", "ExposeForeignTaskRows", "ForgetHistory", "BlankFallback", "UnmountHiddenFrame",
               "ExposeForeignProjectStatus", "IgnoreSignalOwner", "IgnoreSupersededSignal", "AcceptDeletedSignal", "ReplayStealsFocus",
               "WorkStealsFocus"),
              ("TypeOK", "ProjectScopeCorrect", "ThreadScopeCorrect", "EveryMountedRowIsOwned", "HistoryRemainsVisible", "FallbackSelectsAvailable",
               "HiddenFrameRetained", "ProjectStatusOwned", "AutoOpenOwnerMatches", "AutoOpenUsesLatestSignal",
               "AutoOpenRequiresPresentInstance", "ReplayDoesNotOpen", "WorkAvailabilityKeepsFocus"), ()),
        Model(
            "speech-capture", ROOT / "models" / "mobile" / "SpeechCapture.tla",
            ("AutoMP4Unchanged", "SnapshotBeforeTail", "SkipConvertedLimit", "IgnoreCancelledConversion"),
            ("TypeOK", "ASRCompatible", "FinalChunkRetained", "ConvertedBytesBounded", "CancelledNeverPublished"),
            (), ("CaptureEventuallySettles",),
        ),
        Model(
            "speech-playback", ROOT / "models" / "mobile" / "SpeechPlayback.tla",
            ("RefreshCancelsPaired", "AdvanceBeforeDrain", "DropLastSegment", "IgnoreAuthorityLoss"),
            ("TypeOK", "PairedRefreshKeepsOwner", "NextPartWaitsForDrain", "SuccessIncludesAllAudio", "AuthorityLossStopsAudio"),
            (("Segments", 3), ("Samples", 2), ("RefreshBudget", 2)), ("PlaybackEventuallySettles",),
        ),
        Model(
            "direct-responses-history", ROOT / "models" / "mobile" / "DirectResponsesHistory.tla",
            ("ReplayOutputText", "DropAssistantHistory"),
            ("TypeOK", "RequestsUseInputTypes", "HistoryPreserved"),
            (),
        ),
        Model(
            "pairlink-lan", ROOT / "models" / "mobile" / "PairlinkLAN.tla",
            ("AcceptLateAttach", "AcceptRelayOnLAN", "IgnoreExpiredAuthority", "ReplayUnknownWrite"),
            ("TypeOK", "FallbackFencesLateLAN", "OnlyCurrentPathDispatches",
             "ExpiredCannotDispatch", "WriteIsNotReplayed"),
            (),
        ),
        Model(
            "responses-transport", ROOT / "models" / "provider" / "ResponsesTransport.tla",
            ("CloseOnStaleCallback", "DecodeEmptyHeartbeat", "RetainEmptyFrameName"),
            ("TypeOK", "SilenceRequired", "HeartbeatIsNotJSON", "FrameNameIsScoped"),
            (),
        ),
        Model(
            "dial-recovery", ROOT / "models" / "provider" / "DialRecovery.tla",
            ("LoseLiveDialTimeout", "RetryAfterConnection", "RetryAfterStop", "RepeatRecovery"),
            ("TypeOK", "LiveFirstDialCanRecover", "NoReplayAfterDispatch", "NoReconnectAfterStop", "OneReconnect"),
            (),
        ),
        Model(
            "chat-heartbeats", ROOT / "models" / "provider" / "ChatHeartbeat.tla",
            ("SpendHeartbeatBudget", "DecodeEmptyHeartbeat", "HeartbeatAsProgress", "DropErrorBoundary"),
            ("TypeOK", "HeartbeatDoesNotFail", "AdmissionNeedsModelContent", "ErrorFrameSettlesWithoutClose"),
            (),
        ),
        Model("model-mode", ROOT / "models" / "lifecycle" / "ModelModeAdmission.tla",
              ("SampleThenCommit", "DropBoundCatalog", "RewriteRecoveredModel", "RecoverBeforeDiscovery", "IgnoreRevocation"),
              ("TypeOK", "SwitchIsIdle", "BoundCatalogSurvives", "RecoveryKeepsBinding", "RecoveryWaitsForDiscovery", "RevocationClosesSource"), ()),
        Model("mcp-call-recovery", ROOT / "models" / "mcp" / "MCPCallRecovery.tla",
              ("RetryUncertain", "IgnoreBlock", "RenewAgain", "LeaveManagerRunning", "BlockDeadline",
               "BlockMissing", "DispatchMissing", "AllowToolError", "BlockRateLimit", "BlockWrongType", "DispatchWrongType"),
              ("TypeOK", "VerifiedBeforeRetry", "OneReplacement", "NoWorkAfterBlock",
               "ManagerCancellationRequested", "DeadlineKeepsAdmission", "MissingKeepsAdmission",
               "MissingNeverDispatches", "RemoteErrorBlocks", "RateLimitKeepsAdmission",
               "WrongTypeKeepsAdmission", "WrongTypeNeverDispatches"), ()),
        Model(
            "concurrency-cap", ROOT / "models" / "swarm" / "ConcurrencyCap.tla",
            ("ShrinkKeepsHolders", "NormalizeInvalidSave"),
            ("TypeOK", "HoldersWithinCap", "InvalidSaveRefused"),
            (("MaxWorkers", 3),),
        ),
        Model(
            "phone-roster", ROOT / "models" / "mobile" / "PhoneRoster.tla",
            ("IgnoreTimeout", "ErrorKillsRunning", "RetainRevives", "CountEachSpawn", "ReadyMovesCursor"),
            ("TypeOK", "DeadStaysDead", "ErrorDoesNotRetire", "CountAgrees", "CursorStable"),
            (),
        ),
        Model(
            "generation-recovery", ROOT / "models" / "generation" / "ModelGenerationRecovery.tla",
            ("NoJoin",),
            ("TypeOK", "RecoveredHistoryOwnsEpoch", "RecoveryUsesCappedInput",
             "OneDurableClaimPerTurn", "CancellationDoesNotStartRecovery",
             "RequestBudgetConserved", "CapCauseRetained"),
            (("MaxRequests", 3), ("InitialRequestsSpent", 2)),
        ),
        Model(
            "worker-stream-recovery", ROOT / "models" / "generation" / "WorkerStreamRecovery.tla",
            ("EndOnFirstReset", "ReplayFromStart", "RecoverBeforeResponse"),
            ("TypeOK", "FirstResetDoesNotFinish", "PreviousToolStaysSettled", "ReplacementResponsePrecedesRecovery"),
            (),
        ),
        Model(
            "worker-generation-receipts", ROOT / "models" / "generation" / "WorkerGenerationReceipts.tla",
            ("LoseStartGeneration", "LoseAdapterTerminalGeneration", "LosePendingGeneration"),
            ("TypeOK", "StartBelongsToWorker", "TerminalBelongsToWorker"), (),
        ),
        Model(
            "route", ROOT / "models" / "provider" / "RouteRecovery.tla",
            ("UnboundedRouteRecovery", "ExhaustionStartsModelRetry"),
            ("TypeOK", "RouteRefusalStops", "NoRetryAfterExhaustion"),
            (("Cap", 3), ("MaxProbes", 9)),
        ),
        Model(
            "scheduled-report-backlog", ROOT / "models" / "scheduling" / "ScheduledReportBacklog.tla",
            ("SeparateDuplicates", "IgnoreBoundary", "IgnoreAction", "DropReceipt"),
            ("TypeOK", "RetainCalls", "OnePublication", "SeparateWork"),
            (),
        ),
        Model(
            "scheduled-report-loop", ROOT / "models" / "scheduling" / "ScheduledReportLoop.tla",
            ("CallIDOnly", "MoveDeadline", "KeepRequesting"),
            ("TypeOK", "OneCandidatePerFinding", "OneDeadline", "BoundedRequests"),
            (("Limit", 4),),
        ),
        Model(
            "scheduled-check-correction", ROOT / "models" / "scheduling" / "ScheduledCheckCorrection.tla",
            ("ForgetSpentOnRestart", "DispatchOnWriteFailure"),
            ("TypeOK", "OneCorrectionPerTurn", "CorrectionRequiresReceipt"),
            (),
        ),
        Model(
            "scheduled-outcome", ROOT / "models" / "scheduling" / "ScheduledCheckOutcome.tla",
            ("PublishPreamble", "IgnoreLimit", "CarryAcrossResult", "IgnoreOwner"),
            ("TypeOK", "RejectPreamble", "OnlyCurrentRunCounts", "ConsecutiveOnly", "PauseAtLimit"),
            (("Limit", 3),),
        ),
        Model(
            "gateway-responses", ROOT / "models" / "provider" / "GatewayResponses.tla",
            ("ReplayAfterHostedWork", "ReplayReportedFailure", "ForgetSettledWork", "TrustForeignReceipt",
             "EOFIsSuccess", "WaitAfterCompleted", "FallbackAfterAmbiguousPost", "ReconnectAfterHeaderTimeout",
             "RetryAfterStop", "ReplaceTerminalWithStop", "ReplayStateCommitFailure", "ReplayLoggingRefusal"),
            ("TypeOK", "ObservedWorkIsNotReplayed", "ForeignReceiptCannotFence",
             "SuccessRequiresTerminal", "CompletedReleasesBody", "FallbackRequiresRejection",
             "HeaderTimeoutDoesNotReplay", "StopPreventsDispatch", "ObservedTerminalKeepsCause", "StateCommitStopsReplay",
             "LoggingRefusalStopsReplay"),
            (),
        ),
        Model(
            "gateway-completion", ROOT / "models" / "provider" / "GatewayCompletion.tla",
            ("DropSnapshotAfterAnyDelta", "OverwriteConflict"),
            ("TypeOK", "CompatibleSnapshotIsComplete", "AlreadyVisibleIsPreserved"),
            (),
        ),
        Model(
            "renderer-recovery", ROOT / "models" / "desktop" / "RendererRecovery.tla",
            ("AcceptUnverifiedPaint", "IgnorePresentedFrame", "UnknownCountsAsFlat", "BlankSkipsReload",
             "BackgroundSpendsRecovery"),
            ("TypeOK", "HealthRequiresCurrentPaint", "VisibleFlatIsNotHealthy", "UnknownPreservesSnapshot",
             "ReplacementFollowsReload", "RecoveryStaysInForeground"),
            (("MaxProbes", 3), ("MaxReplacements", 2)),
        ),
        Model(
            "diagram-paint", ROOT / "models" / "desktop" / "DiagramPaint.tla",
            ("IgnoreEdge", "IgnorePixels", "IgnoreElements", "IgnoreText", "IgnoreBytes"),
            ("TypeOK", "MountedEdge", "MountedPixels", "MountedElements",
             "MountedText", "MountedBytes"),
            (("MaxEdge", 4), ("MaxPixels", 6), ("MaxElements", 2),
             ("MaxText", 2), ("MaxBytes", 2), ("Bound", 5)),
        ),
        Model(
            "installed-skills", ROOT / "models" / "skills" / "InstalledSkills.tla",
            ("PublishWithoutValidation", "PublishOverExisting", "CleanupBeforeHide",
             "ReadOtherProject", "LoadFallsBackToLearned", "ListIncludesBody", "ReviewTouchesInstall",
             "PublishAfterProjectDeletion"),
            ("TypeOK", "VisibleBundleValidated", "ExistingBundlePreserved", "RemovedBundleHidden",
             "ReadIsProjectScoped", "LoadIsExternalOnly", "ListDisclosesMetadataOnly", "ReviewPreservesInstalled",
             "ProjectDeletionIsFinal"),
            (),
        ),
        Model(
            "distillation-progress", ROOT / "models" / "knowledge" / "DistillationProgress.tla",
            ("FinishAfterFirstBatch", "AdvanceBeforeAcceptance", "ForgetCursorOnResume",
             "CountIncompleteRecord", "ForgetSegmentOnResume"),
            ("TypeOK", "AcceptBeforeAdvance", "KeepCheckpoint", "CompleteCoversScope"), (),
        ),
        Model(
            "project-distillation", ROOT / "models" / "knowledge" / "ProjectDistillation.tla",
            ("AllowConcurrent", "AllowForeignSource", "ReceiptWithoutWrite"),
            ("TypeOK", "OneManualRun", "ScopedWrites", "RealReceipts"),
            (),
        ),
        Model(
            "graph-store", ROOT / "models" / "graph" / "GraphStore.tla",
            ("SkipVersionCheck", "ReplayChangedBody", "MergeTwoSubjects", "ConfirmWithoutEvidence",
             "RewriteIdentity", "WriteAfterDelete", "AdditiveOverwrites"),
            ("TypeOK", "NoLostUpdate", "ReplayNeedsSameBody", "RefusesTwoSubjects",
             "ConfirmedHasEvidence", "IdentityKeyStable", "NoWriteAfterDelete",
             "AdditiveKeepsAttributes"),
            (("MaxVersion", 4),),
        ),
        Model(
            "graph-picture", ROOT / "models" / "graph" / "GraphPicture.tla",
            ("DropPhraseNeighbor", "DrawPhrase", "AddScope", "InventFact"),
            ("TypeOK", "PhraseHidden", "RealSubjectsVisible", "FactsAreStored", "NoSyntheticScope"),
            (),
        ),
        Model(
            "graph-record", ROOT / "models" / "graph" / "GraphRecord.tla",
            ("BypassOwner", "TrustClaimedEvidence", "HoldForGraph"),
            ("TypeOK", "AuthorizedWrite", "ScopedEvidence", "AdmittedAnswerPublishes"),
            (),
        ),
        Model(
            "graph-local-projection", ROOT / "models" / "graph" / "GraphLocalProjection.tla",
            ("ScanLegacy", "TrustUnpairedResult", "IgnoreClear", "ReplayTwice", "HoldAnswer"),
            ("TypeOK", "NewTurnsOnly", "PairedResultsOnly", "ClearCancelsPending", "ReceiptCommitsOnce",
             "AnswerPublishes"),
            (),
        ),
        Model(
            "graph-revision", ROOT / "models" / "graph" / "GraphRevision.tla",
            ("RefuseAdvances", "ClearStays", "ApplyOlder", "PreviewBumpsRevision"),
            ("TypeOK", "RefusedDoesNotAdvance", "ClearAdvances", "ClientKeepsNewer",
             "PreviewIsNotRevision"),
            (("MaxRev", 3),),
        ),
        Model(
            "graph-delivery", ROOT / "models" / "graph" / "GraphDelivery.tla",
            ("CompareRevisionOnly", "KeepOldOwnerPicture", "ApplyObsoleteRead"),
            ("TypeOK", "PollAnnouncesOwner", "PictureBelongsToAnnouncedOwner"),
            (),
        ),
        Model(
            "graph-replay", ROOT / "models" / "graph" / "GraphReplay.tla",
            ("IgnoreSourceRound", "AcceptChangedBody", "ExtractAnswersAsk",
             "ClearBeforeAdmission", "ClearInPlanning", "IgnoreConfirmedOwner", "LocalCallsModel",
             "DelayBasicSubjects", "ShareBasicStageReceipt", "BasicRelationsBeforeSubjects", "ShareBasicWithAdvanced"),
            ("TypeOK", "NewSourceGetsItsOwnReceipt", "RetryUsesOriginalBody",
             "BusyAskSurvives", "BusyGraphSurvives", "PlanningGraphSurvives", "ClearHonorsConfirmedOwner",
             "OnlySemanticCallsModel", "BasicSubjectsAreVisible", "BasicRelationsFollowSubjects",
             "BasicRelationCompletionHasReceipt"),
            (),
        ),
        Model(
            "ios-startup", ROOT / "models" / "mobile" / "IOSStartupPrompt.tla",
            ("SyncConfigPrompt", "InstallAfterNavigation"),
            ("TypeOK", "StartupPromptReturns", "ConfigBeforeScript"),
            (),
        ),
        Model(
            "backup", ROOT / "models" / "backup" / "DataBackup.tla",
            ("AllowWhileBusy", "IgnoreFinalizingWork", "SkipRollback", "AllowForeignIdentity"),
            ("TypeOK", "RestoringImpliesIdle", "SnapshotNeverLost", "ForeignUnchanged"),
            (),
        ),
        Model(
            "side-chat", ROOT / "models" / "sidechat" / "SideChat.tla",
            ("UseMainSend", "RebindContext", "SkipReplyOwner", "EnableSideTools", "HoldMainDuringModel", "DiscardOnHide"),
            ("TypeOK", "SideLeavesMainUntouched", "ModelReadsBoundThread",
             "ReplyMatchesActiveOwner", "SideHasNoTools", "MainCanAdvanceWhileSideWaits",
             "SavedHistorySurvivesHide"),
            (),
        ),
        Model(
            "mobile-side-chat", ROOT / "models" / "sidechat" / "MobileSideChat.tla",
            ("SkipAdmission", "AllowOverlapping", "IgnoreCancelOwner", "KeepRetiredJob", "ApplyStaleFrame", "IgnoreFrameLink", "CommitDelta", "CommitError", "ReplayOnReconnect",
             "SkipFreshMeta", "KeepOldLibraryHistory"),
            ("TypeOK", "AuthorizedStart", "OneJobPerLink", "CancelMatchesLinkAndThread", "RetiredLinkHasNoJob",
             "CurrentRequestOwnsFrames", "HistoryRequiresTerminal", "NoReconnectReplay", "HistoryStaysInLibrary"),
            (),
        ),
        Model(
            "peer-inventory", ROOT / "models" / "native" / "PeerInventory.tla",
            ("NumericPIDOwnsChildren", "IgnoreClaims", "IgnoreSameUIDChildren", "IgnoreActiveController"),
            ("TypeOK", "ClaimsRequired", "SameUIDChildrenRefuse", "ActiveControllerBusy", "ForeignReuseDoesNotBlock"),
            (),
        ),
        Model(
            "device-login", ROOT / "models" / "account" / "DeviceLogin.tla",
            ("RequireBrowser", "PublishUnsafe", "RetainTerminalURL", "BypassApproval", "LaunchWithoutOptIn"),
            ("TypeOK", "ManualLoginAvailable", "OnlyValidatedURL", "TerminalHidesURL", "ApprovalRequired", "BrowserLaunchRequiresOptIn"),
            (),
        ),
        Model(
            "linux-release", ROOT / "models" / "release" / "LinuxRelease.tla",
            ("ArmOnly", "IgnoreMachine", "IgnoreReceipt", "RebuildPublic"),
            ("TypeOK", "BothArchitecturesSupported", "MachineMatchesName", "ReceiptMatchesNewUpload", "PublicBytesPreserved"),
            (),
        ),
        Model(
            "account", ROOT / "models" / "account" / "AccountCatalog.tla",
            ("StaleObservation", "UnsealedLogout"),
            ("TypeOK", "PublishedAgrees"),
            (),
        ),
        Model(
            "default-source", ROOT / "models" / "account" / "DefaultSourceChoice.tla",
            ("BadgeIgnoresSource", "ServerChoiceHidden", "OfficialKeepsOwnProviders", "OfficialListsOwnProviders"),
            ("TypeOK", "BadgeMatchesStart", "ServerChoiceVisible", "OfficialStartsOnServer", "OfficialHidesOwnProviders"),
            (),
        ),
        Model(
            "collection-view", ROOT / "models" / "lifecycle" / "WorkerCollectionView.tla",
            ("GateOnTranscriptRunning", "DeclineShownAsIdle"),
            ("TypeOK", "RunningPauseStaysActionable", "StoppedViewIsIdle",
             "DeclineWhileRunningIsClosing"),
            (),
        ),
        Model(
            "followup-delivery", ROOT / "models" / "lifecycle" / "FollowupDelivery.tla",
            ("SplitInterrupt", "QueueFallbackAnswers", "LiveSteerWithoutInput"),
            ("TypeOK", "InterruptMatchesDelivery", "ExplicitQueueNeverAnswers", "DeliveryHasSavedInput"), (),
        ),
        Model(
            "collection-admission", ROOT / "models" / "lifecycle" / "WorkerCollectionAdmission.tla",
            ("ReleaseAdmissionLater", "DeclineSkipsLog", "StopIgnored"),
            ("TypeOK", "AdmissionClosedAfterResume", "NoDeclineAfterResume", "StopPrecedesResume"),
            (),
        ),
        Model(
            "worker-progress", ROOT / "models" / "lifecycle" / "WorkerProgress.tla",
            ("ReleaseAsFinal", "WithholdProgress"), ("TypeOK", "CompletionRequiresCollection", "VerifiedProgressYieldsNoCard"), (),
        ),
        Model(
            "goal-final-wait", ROOT / "models" / "lifecycle" / "GoalFinalWorkerWait.tla",
            ("FreezeAfterOneWake",),
            ("TypeOK", "RunningGoalDoesNotAskHuman", "GoalFinishDoesNotStick"),
            (),
        ),
        Model(
            "lifecycle", ROOT / "models" / "lifecycle" / "EngineLifecycle.tla",
            ("DeadlineKillsChild", "RestoreBeforeListen", "StopRacesRestore", "PresenceAfterWindow", "HeadlessWaiterUnheld",
             "IdleCommitNonAtomic", "FinishUngated", "SummaryUsesWriteBudget", "ParkedNotCheckpointed", "IdleCountsOnlyManagers",
             "ParkedAdmissionNonAtomic", "ParkedOwnerCheckedLate", "RestoreOwnerCheckedLate", "SkipParkedIndexEntry", "IgnoreFailureRetry",
             "IgnoreHostUpdateHold", "HandoffIgnoresTransfer", "DropFollowupWhileUnavailable",
             "HandoffAfterIdle", "IdleIgnoresTransfer", "OpenHandleMeansAlive", "LateStopAccess", "EarlyForce", "AutoForce", "ElevateSuccessor", "StopBeforeConsent"),
            ("TypeOK", "WorkHasLiveOwner", "CheckpointHasOwner", "StopIsFinal", "WindowHasEngine",
             "RegistryAlwaysAccounted", "RestoreLatestAttempt", "RestoreOwnsProject", "ParkedSuccessorOwnsProject", "SummaryLeavesWriteBudget",
             "ReadyHasNoPendingCheckpoint", "HostUpdateKeepsEngine", "HandoffRespectsTransfer", "FollowupDropRequiresReady",
             "IdleCommitClosesHandoff", "TransferKeepsEngine", "StopDenialPreservesService", "ForceRequiresConsent", "OrdinarySuccessor"),
            (("MaxTurns", 2),),
        ),
        Model(
            "linux-host-recovery", ROOT / "models" / "release" / "LinuxHostRecovery.tla",
            ("NoBootOwner", "SkipJournal", "TouchOriginal", "LoopbackOnly",
             "ActivateBeforeSync", "RestoreAfterCommit", "CompetingLauncher", "DropListener", "CopyBeforeRecord"),
            ("TypeOK", "BootOwnerRequired", "TrialHasDurablePlan", "RetainOriginal",
             "CommitRequiresPair", "EffectsRequireCommittedCandidate", "OneWriter", "RetainedListener", "CloneHasDurableOwner"), (),
            ("EventuallyResolves",),
        ),
        Model(
            "linux-host-data-exchange", ROOT / "models" / "release" / "LinuxHostDataExchange.tla",
            ("OpenBeforeSync", "MoveBeforeJournal", "RestoreCommitted"),
            ("TypeOK", "TrialBeforeRename", "EngineUsesSyncedLayout", "CommittedCandidate"), (),
        ),
        Model(
            "linux-host-install", ROOT / "models" / "release" / "LinuxHostInstall.tla",
            ("EnableWithoutConsent", "RetireWithoutBoot", "SkipIdleRecheck"),
            ("TypeOK", "ConsentBeforeEnable", "BootBeforeRetire", "SingleOwner"), (),
        ),
        Model(
            "project-move", ROOT / "models" / "lifecycle" / "ProjectMoveAdmission.tla",
            ("UnorderedClaim", "UnorderedGoal", "RefusalDropsParked"),
            ("TypeOK", "ClaimOwnsProject", "ResumeReceiptOwnsProject", "RefusalKeepsParked"),
            (),
        ),
        Model(
            "stream", ROOT / "models" / "stream" / "EventStream.tla",
            ("MarkerUnstored", "MarkerAfterUnlock", "CommitOnMarkerFailure", "ReopenWithoutReceipt", "PublishSkippedInsert", "BroadcastAfterUnlock", "DropWhenSlow", "PanelCursorAsChatID", "WorkRevisionAsChatID", "CutDespiteModeChange"),
            ("TypeOK", "ConvergedView", "RetryHasReceipt", "SeqIdentity", "PanelCursorIsIndependent", "StaleEditPreservesHistory"),
            (("MaxSeq", 5), ("Cap", 1)),
        ),
        Model(
            "manager-commentary", ROOT / "models" / "stream" / "ManagerCommentary.tla",
            ("DeferOrdinary", "PublishPrivate", "KeepPrivateInHistory",
             "AcceptWithoutEvidence", "PublishAfterStop"),
            ("TypeOK", "OrdinaryBeforeTool", "PrivateProseNotPublic",
             "PrivateProseNotInHistory", "ClaimAdmissionHasEvidence", "StopKeepsPublishedPrefix"),
            (),
        ),
        Model(
            "scheduling", ROOT / "models" / "scheduling" / "ScheduleAuthorization.tla",
            ("CancelDoesNotRevoke", "ClaimedCancelIgnored", "ManagerCancelledMasksHuman",
             "ContinueGrantsPermission", "LateAllowOverridesCancel", "CommitSkipsPolicyRecheck",
             "RestartForgetsPolicy", "CompactForgetsPolicy", "CancelReceiptNotAtomic",
             "CancelDestinationUnchecked", "RetargetIgnoresStatus", "RepeatedDeleteRevokes"),
            ("TypeOK", "EveryArmAuthorized", "CancellationIsDurable", "CancellationIsAtomic",
             "TerminalDestinationStable", "CancellationKeepsSelectedTarget",
             "ClaimedCancellationStopsReport", "DuplicateDeleteKeepsLaterAllowance"),
            (("MaxAttempts", 2),),
        ),
        Model(
            "schedule-answer", ROOT / "models" / "scheduling" / "ScheduleAnswerAdmission.tla",
            ("TreatExternalAsLocal", "ExternalSkipsLocal", "TrustInvalidExternal", "SkipCommitRecheck",
             "RequireExternalNew", "PermitMissingLocalNew"),
            ("TypeOK", "ExternalOnlyAvoidsCorrection", "ExternalOnlyDoesNotFail",
             "LocalPublicationRequiresEvidence", "MalformedExternalStaysPrivate", "PublishedLocalUsesCurrentRow",
             "ExternalDoesNotRequireNew", "MissingLocalNewStaysPrivate"),
            (), ("ExternalOnlyEventuallyPublishes",),
        ),
        Model(
            "schedule-report-final", ROOT / "models" / "scheduling" / "ScheduleReportFinal.tla",
            ("ReportRefusalHidesFinal", "ReportRefusalTrustsFinal"),
            ("TypeOK", "VerifiedFinalNeedsNoCorrection", "FinalPublicationRequiresCheck"),
            (),
        ),
        Model(
            "consent", ROOT / "models" / "scheduling" / "WakeConsentTimeline.tla",
            ("ClassificationCompletionOverridesSequence", "CancelDeduplicatesByThread",
             "DuplicateDeleteAppendsDeny", "PendingInputDoesNotBlock", "HumanCancelDoesNotWithdraw"),
            ("TypeOK", "EveryArmAuthorized", "SettledPolicyMatchesLatestIntent", "ExactIDReceiptUniqueness",
             "LaterAllowanceSurvivesDuplicate"),
            (("MaxHumanEvents", 5),),
        ),
        Model(
            "wake-backfill", ROOT / "models" / "scheduling" / "WakePolicyBackfill.tla",
            ("PerTurnBudget", "SkipWritePolicyRecheck"),
            ("TypeOK", "EveryArmAuthorized", "PendingBackfillAdvances"),
            (("BatchSize", 16), ("InitialInputs", 20)),
            ("EventuallySettled",),
        ),
    )
}


# One publication protocol with finite input variants; existing model inputs stay unchanged.
_ASKPUB_SAFETY = (
    "TypeOK", "ObservedSourceFactRetained", "NoInvalidToolAdmission", "NoInvalidCallPublication",
    "NoNewToolAfterOwnerCancel", "ExecutedCleanCallPublishedWhenUIDone", "WaiterKeepsContextIdentity",
    "CheckpointPendingKeepsIdentity", "AcknowledgementKeepsContextIdentity",
    "CheckpointAcknowledgementKeepsIdentity", "ExternalUnknownNotInventedSuccess",
)
for _name, _kind, _outcome, _complete, _finish in (
    ("ask-publication", "ask", "clean_eof", True, False),
    ("ask-publication-external", "external", "clean_eof", True, False),
    ("ask-publication-finish", "ask", "clean_eof", True, True),
    ("ask-publication-error", "ask", "source_error", True, False),
    ("ask-publication-incomplete", "ask", "clean_eof", False, False),
):
    MODELS[_name] = Model(
        _name, ROOT / "models" / "generation" / "AskPublicationBoundary.tla",
        ("LateConsumerCancelMasksEOF", "WaiterUsesStoreIdentityOnly"), _ASKPUB_SAFETY,
        (("ToolKind", f'"{_kind}"'), ("SourceOutcome", f'"{_outcome}"'),
         ("CompleteCall", "TRUE" if _complete else "FALSE"),
         ("FinishPresent", "TRUE" if _finish else "FALSE"), ("CallID", '"opaque-invocation-id"')),
    )


# Only these protocols separate observed guard-removal obligations from the
# other safety properties checked on every current input variant. Unlisted
# models retain the original requirement to seed every non-TypeOK invariant.
SEEDED_GUARD_OBLIGATIONS = {
    ROOT / "models" / "panels" / "PanelProducer.tla": {
        "DropObservedResult": ("ObservedResultsRetained", "ReturnedObservationsApplied"),
        "FinishBeforeJoin": ("ReturnWaitsForJoin", "ReturnedObservationsApplied"),
        "NonCanonicalIdentity": ("RequestsAtMostOnce",),
    },
    ROOT / "models" / "generation" / "ModelGenerationRecovery.tla": {
        "NoJoin": ("RecoveredHistoryOwnsEpoch",),
    },
    ROOT / "models" / "generation" / "AskPublicationBoundary.tla": {
        "LateConsumerCancelMasksEOF": ("ExecutedCleanCallPublishedWhenUIDone",),
        "WaiterUsesStoreIdentityOnly": ("WaiterKeepsContextIdentity", "CheckpointPendingKeepsIdentity"),
    },
}


@dataclass(frozen=True)
class Case:
    name: str
    source: str
    switches: frozenset[str] = field(default_factory=frozenset)
    # None: every safety invariant holds. Otherwise the invariant TLC must report.
    violates: str | None = None
    # A witness checks only its own invariant, which the design must violate.
    witness: str | None = None
    model: str = "lifecycle"

    def invariants(self) -> tuple[str, ...]:
        if self.witness:
            return (self.witness,)
        if self.violates:
            return ("TypeOK", self.violates)
        return MODELS[self.model].safety

    def expected(self) -> str | None:
        return self.witness or self.violates


def _case(name: str, source: str, switches: tuple[str, ...] = (), violates: str | None = None,
          witness: str | None = None, model: str = "lifecycle") -> Case:
    return Case(name, source, frozenset(switches), violates, witness, model)


def _stream(name: str, source: str, switches: tuple[str, ...] = (), violates: str | None = None,
            witness: str | None = None) -> Case:
    return _case(name, source, switches, violates, witness, "stream")


def _scheduling(name: str, source: str, switches: tuple[str, ...] = (), violates: str | None = None,
                witness: str | None = None) -> Case:
    return _case(name, source, switches, violates, witness, "scheduling")


def _consent(name: str, source: str, switches: tuple[str, ...] = (), violates: str | None = None,
             witness: str | None = None) -> Case:
    return _case(name, source, switches, violates, witness, "consent")


def _askpub(name: str, source: str, switches: tuple[str, ...] = (), violates: str | None = None,
            witness: str | None = None, model: str = "ask-publication") -> Case:
    return _case(name, source, switches, violates, witness, model)


CASES: tuple[Case, ...] = (
    _case("profile-admission-current", "C-046 current", model="profile-admission"),
    _case("profile-admission-lastwins", "C-046 duplicate key", ("LastWins",), "Admission", model="profile-admission"),
    _case("profile-admission-repairbytes", "C-046 invalid bytes", ("RepairBytes",), "Admission", model="profile-admission"),
    _case("profile-admission-trustwindow", "C-046 invalid window", ("TrustWindow",), "Admission", model="profile-admission"),
    _case("profile-admission-keepprevious", "C-046 stale profile", ("KeepPrevious",), "Admission", model="profile-admission"),
    _case("profile-admission-vendor", "C-046 hidden name", ("Vendor",), "Identity", model="profile-admission"),
    _case("profile-admission-tracebody", "C-046 trace disclosure", ("TraceBody",), "Private", model="profile-admission"),
    _case("profile-admission-ignoreempty", "C-046 empty tools", ("IgnoreEmpty",), "Intersection", model="profile-admission"),
    _case("profile-admission-ignorelocal", "C-046 local switches", ("IgnoreLocal",), "Intersection", model="profile-admission"),
    _case("profile-admission-ignorelist", "C-046 ignored list", ("IgnoreList",), "Intersection", model="profile-admission"),
    _case("profile-admission-restrictedmcp", "C-046 MCP", ("RestrictedMCP",), "Isolation", model="profile-admission"),
    _case("profile-admission-localleak", "C-046 personal source", ("LocalLeak",), "Personal", model="profile-admission"),
    _case("profile-admission-reach-empty", "C-046 witness", witness="NeverEmpty", model="profile-admission"),
    _case("profile-admission-reach-omitted", "C-046 witness", witness="NeverOmitted", model="profile-admission"),
    _case("profile-admission-reach-revoke", "C-046 witness", witness="NeverRevoke", model="profile-admission"),
    _case("profile-admission-reach-personal", "C-046 witness", witness="NeverPersonal", model="profile-admission"),
    _case("history-admission-current", "C-036 current", model="history-admission"),
    _case("history-admission-ignorereceipt", "C-036 lost receipt", ("IgnoreReceipt",), "Authorized", model="history-admission"),
    _case("history-admission-trustrewrite", "C-036 altered receipt", ("TrustRewrite",), "Authorized", model="history-admission"),
    _case("history-admission-stalescope", "C-036 stale binding", ("StaleScope",), "Ownership", model="history-admission"),
    _case("history-admission-globalfallback", "C-036 scope fallback", ("GlobalFallback",), "Ownership", model="history-admission"),
    _case("history-admission-admitwrite", "C-036 write path", ("AdmitWrite",), "Readonly", model="history-admission"),
    _case("history-admission-privateroot", "C-036 internal table", ("PrivateRoot",), "Public", model="history-admission"),
    _case("history-admission-wrongowner", "C-036 private tool payload", ("WrongOwner",), "Public", model="history-admission"),
    _case("history-admission-crossproject", "C-036 foreign projection", ("CrossProject",), "Scoped", model="history-admission"),
    _case("history-admission-cliprow", "C-036 cut row", ("ClipRow",), "Whole", model="history-admission"),
    _case("history-admission-losetext", "C-036 changed text", ("LoseText",), "Whole", model="history-admission"),
    _case("history-admission-overbudget", "C-036 missing envelope", ("OverBudget",), "Budget", model="history-admission"),
    _case("history-admission-inferreport", "C-036 implicit report", ("InferReport",), "Explicit", model="history-admission"),
    _case("history-admission-reach-schema", "C-036 witness", witness="NeverSchema", model="history-admission"),
    _case("history-admission-reach-global", "C-036 witness", witness="NeverGlobal", model="history-admission"),
    _case("history-admission-reach-truncate", "C-036 witness", witness="NeverTruncate", model="history-admission"),
    _case("history-admission-reach-move", "C-036 witness", witness="NeverMove", model="history-admission"),
    _case("history-receipt-current", "C-036 current", model="history-receipt"),
    _case("history-receipt-skipcheck", "C-036 skipped", ("SkipCheck",), "Atomic", model="history-receipt"),
    _case("history-receipt-trustinsert", "C-036 rewritten", ("TrustInsert",), "Atomic", model="history-receipt"),
    _case("history-receipt-loseowner", "C-036 owner", ("LoseOwner",), "Atomic", model="history-receipt"),
    _case("history-receipt-forgetmode", "C-036 edit", ("ForgetMode",), "Confirmed", model="history-receipt"),
    _case("history-receipt-lateread", "C-036 late cancellation", ("LateRead",), "Stopped", model="history-receipt"),
    _case("history-receipt-erasestart", "C-036 lost committed start", ("EraseStart",), "Atomic", model="history-receipt"),
    _case("history-receipt-keepinvalid", "C-036 bad transaction", ("KeepInvalid",), "Atomic", model="history-receipt"),
    _case("history-receipt-commitcancelled", "C-036 canceled insert", ("CommitCancelled",), "Atomic", model="history-receipt"),
    _case("history-receipt-publishfailed", "C-036 publish after failed verification", ("PublishFailed",), "Published", model="history-receipt"),
    _case("history-receipt-reach-rollback", "C-036 witness", witness="NeverRollback", model="history-receipt"),
    _case("history-receipt-reach-late", "C-036 witness", witness="NeverLate", model="history-receipt"),
    _case("history-receipt-reach-edit", "C-036 witness", witness="NeverEdit", model="history-receipt"),
    _case("live-call-current", "C-067 owner, consent and teardown", model="live-call"),
    _case("live-call-scope", "C-067 changed account or model", ("ReuseScope",), "Scoped", model="live-call"),
    _case("live-call-consent", "C-067 capture without a request", ("SkipConsent",), "Consented", model="live-call"),
    _case("live-call-late-grant", "C-067 stale permission after close", ("LateGrant",), "Stopped", model="live-call"),
    _case("live-call-retain", "C-067 camera kept on revocation", ("KeepMedia",), "Stopped", model="live-call"),
    _case("live-call-barge", "C-067 interruption ignored", ("IgnoreBarge",), "Interrupted", model="live-call"),
    _case("live-call-reach-both", "C-067 camera plus display", witness="NeverShared", model="live-call"),
    _case("live-call-reach-ended", "C-067 stop after interruption", witness="NeverClean", model="live-call"),
    _case("conversation-share-current", "C-066 reviewed snapshot", model="conversation-share"),
    _case("conversation-share-null", "C-066 JSON null selects message zero", ("AcceptNull",), "Unambiguous", model="conversation-share"),
    _case("conversation-share-implicit", "C-066 local download or dismissal", ("Implicit",), "Explicit", model="conversation-share"),
    _case("conversation-share-stale", "C-066 conversation edited", ("ReuseRevision",), "Fresh", model="conversation-share"),
    _case("conversation-share-account", "C-066 different login", ("SwitchOwner",), "SameAccount", model="conversation-share"),
    _case("conversation-share-all", "C-066 unchecked content", ("SendAll",), "SelectedOnly", model="conversation-share"),
    _case("conversation-share-retry", "C-066 lost creation receipt", ("Replay",), "Once", model="conversation-share"),
    _case("conversation-share-id", "C-066 management ID used to read", ("AcceptID",), "ExactKey", model="conversation-share"),
    _case("conversation-share-retired", "C-066 expired or revoked", ("ReadRetired",), "Active", model="conversation-share"),
    _case("conversation-share-refuse", "C-066 valid reader refused", ("DropValid",), "Available", model="conversation-share"),
    _case("conversation-share-reach-read", "C-066 valid read", witness="NeverRead", model="conversation-share"),
    _case("conversation-share-reach-lost", "C-066 lost receipt and revoked", witness="NeverLost", model="conversation-share"),
    _case("backup-download-current", "C-044 current", model="backup-download"),
    _case("backup-download-onrefusal", "C-044 refused export", ("OnRefusal",), "Available", model="backup-download"),
    _case("backup-download-successonly", "C-044 failed handoff leak", ("SuccessOnly",), "Released", model="backup-download"),
    _case("backup-download-earlyrelease", "C-044 early release", ("EarlyRelease",), "Held", model="backup-download"),
    _case("backup-download-successonerror", "C-044 false success", ("SuccessOnError",), "Truthful", model="backup-download"),
    _case("backup-download-wrongarchive", "C-044 wrong file", ("WrongArchive",), "Selected", model="backup-download"),
    _case("backup-download-retryclick", "C-044 repeated click", ("RetryClick",), "Single", model="backup-download"),
    _case("backup-download-reach-success", "C-044 witness", witness="NeverSuccess", model="backup-download"),
    _case("backup-download-reach-refusal", "C-044 witness", witness="NeverRefusal", model="backup-download"),
    _case("backup-download-reach-prepare", "C-044 witness", witness="NeverPrepare", model="backup-download"),
    _case("keyword-repair-current", "C-008 keyword migration", model="keyword-repair"),
    _case("keyword-repair-losepending", "C-008 pending lost", ("LosePending",), "Complete", model="keyword-repair"),
    _case("keyword-repair-emptyonly", "C-008 partial documents", ("EmptyOnly",), "Complete", model="keyword-repair"),
    _case("keyword-repair-trusttable", "C-008 missing hooks", ("TrustTable",), "Hooked", model="keyword-repair"),
    _case("keyword-repair-halfinstall", "C-008 partial installation", ("HalfInstall",), "RollbackDDL", model="keyword-repair"),
    _case("keyword-repair-ignoreskip", "C-008 zero row write", ("IgnoreSkip",), "Complete", model="keyword-repair"),
    _case("keyword-repair-ignorerewrite", "C-008 altered document", ("IgnoreRewrite",), "Complete", model="keyword-repair"),
    _case("keyword-repair-partialcommit", "C-008 failed transaction", ("PartialCommit",), "RollbackDoc", model="keyword-repair"),
    _case("keyword-repair-showstale", "C-008 stale result", ("ShowStale",), "Fresh", model="keyword-repair"),
    _case("keyword-repair-rebuildshort", "C-008 unnecessary work", ("RebuildShort",), "Selective", model="keyword-repair"),
    _case("keyword-repair-stalesnapshot", "C-008 concurrent edit", ("StaleSnapshot",), "Complete", model="keyword-repair"),
    _case("keyword-repair-reach-retry", "C-008 witness", witness="NeverRetry", model="keyword-repair"),
    _case("keyword-repair-reach-installed", "C-008 witness", witness="NeverInstalled", model="keyword-repair"),
    _case("keyword-repair-reach-ignored", "C-008 witness", witness="NeverIgnored", model="keyword-repair"),
    _case("local-origin-current", "C-005 local admission", model="local-origin"),
    _case("local-origin-inherited", "C-005 inherited bind", ("PreferConfig",), "PrivateBind", model="local-origin"),
    _case("local-origin-emptyhostlocal", "C-005 empty host", ("EmptyHostLocal",), "PrivateBind", model="local-origin"),
    _case("local-origin-ignoremode", "C-005 web launcher", ("IgnoreMode",), "Shell", model="local-origin"),
    _case("local-origin-desktopoverride", "C-005 desktop bind", ("DesktopOverride",), "PrivateBind", model="local-origin"),
    _case("local-origin-firstonly", "C-005 multiple values", ("FirstOnly",), "ExactOrigin", model="local-origin"),
    _case("local-origin-hostonly", "C-005 invalid components", ("HostOnly",), "ExactOrigin", model="local-origin"),
    _case("local-origin-ignorescheme", "C-005 transport mismatch", ("IgnoreScheme",), "ExactOrigin", model="local-origin"),
    _case("local-origin-matchforeign", "C-005 nonlocal origin", ("MatchForeign",), "ExactOrigin", model="local-origin"),
    _case("local-origin-remoteupgrade", "C-005 remote upgrade", ("RemoteUpgrade",), "RawTerminal", model="local-origin"),
    _case("local-origin-blocklocal", "C-005 valid page blocked", ("BlockLocal",), "Working", model="local-origin"),
    _case("local-origin-reach-local", "C-005 witness", witness="NeverLocal", model="local-origin"),
    _case("local-origin-reach-explicit", "C-005 witness", witness="NeverExplicit", model="local-origin"),
    _case("local-origin-reach-upgrade", "C-005 witness", witness="NeverUpgrade", model="local-origin"),
    _case("composer-focus-current", "C-017 keyboard and picker", model="composer-focus"),
    _case("composer-focus-mainonly", "C-017 quote focus", ("MainOnly",), "Reachable", model="composer-focus"),
    _case("composer-focus-doublepan", "C-017 pan counted twice", ("DoublePan",), "Reachable", model="composer-focus"),
    _case("composer-focus-lockzoom", "C-017 user zoom", ("LockZoom",), "UserZoom", model="composer-focus"),
    _case("composer-focus-releaseforeign", "C-017 foreign pointer", ("ReleaseForeign",), "Trigger", model="composer-focus"),
    _case("composer-focus-keepoutside", "C-017 release elsewhere", ("KeepOutside",), "Discard", model="composer-focus"),
    _case("composer-focus-droponblur", "C-017 early blur", ("DropOnBlur",), "Trigger", model="composer-focus"),
    _case("composer-focus-focusmain", "C-017 wrong draft", ("FocusMain",), "ReturnToEditor", model="composer-focus"),
    _case("composer-focus-opencancelled", "C-017 cancelled press", ("OpenCancelled",), "NoOpen", model="composer-focus"),
    _case("composer-focus-reach-quote", "C-017 witness", witness="NeverQuote", model="composer-focus"),
    _case("composer-focus-reach-cancelled", "C-017 witness", witness="NeverCancelled", model="composer-focus"),
    _case("composer-focus-reach-outside", "C-017 witness", witness="NeverOutside", model="composer-focus"),
    _case("task-notice-current", "C-021 peer notices", model="task-notice"),
    _case("task-notice-folded", "C-021 peer folded on reload", ("FoldPeer",), "AlwaysShown", model="task-notice"),
    _case("task-notice-pc", "C-021 quiet PC drops peer", ("QuietPC",), "AlwaysShown", model="task-notice"),
    _case("task-notice-phone", "C-021 quiet phone drops peer", ("QuietPhone",), "AlwaysShown", model="task-notice"),
    _case("task-notice-type", "C-021 text inferred as peer", ("GuessFromText",), "OnlyPeer", model="task-notice"),
    _case("task-notice-duplicate", "C-021 duplicate replay", ("Duplicate",), "Once", model="task-notice"),
    _case("task-notice-noise", "C-021 visible quiet process", ("ShowQuiet",), "NoNoise", model="task-notice"),
    _case("task-notice-reach-replay", "C-021 fold witness", witness="NeverReplay", model="task-notice"),
    _case("task-notice-reach-quiet", "C-021 phone witness", witness="NeverQuiet", model="task-notice"),
    _case("task-inbox-current", "C-021 task message publication and cursor", model="task-inbox"),
    _case("task-inbox-sender", "C-021 sender lost authority", ("StaleSource",), "Sender", model="task-inbox"),
    _case("task-inbox-destination", "C-021 recipient unavailable", ("StaleTarget",), "Destination", model="task-inbox"),
    _case("task-inbox-original", "C-021 missing or altered event", ("SkipVerify",), "Original", model="task-inbox"),
    _case("task-inbox-durable", "C-021 receipt without insert", ("FakeReceipt",), "Durable", model="task-inbox"),
    _case("task-inbox-manager", "C-021 retired manager notified", ("NotifyOld",), "Manager", model="task-inbox"),
    _case("task-inbox-advisory", "C-021 peer becomes human input", ("AsHuman",), "Advisory", model="task-inbox"),
    _case("task-inbox-cut", "C-021 read cursor crosses cut", ("SplitRead",), "Cut", model="task-inbox"),
    _case("task-inbox-confirmed", "C-021 unconfirmed cursor", ("IgnoreCursor",), "Confirmed", model="task-inbox"),
    _case("task-inbox-forward", "C-021 reread regresses cursor", ("Regress",), "Forward", model="task-inbox"),
    _case("task-inbox-usable", "C-021 valid send lost", ("DropValid",), "Usable", model="task-inbox"),
    _case("task-inbox-reach-notice", "C-021 witness", witness="NeverNotice", model="task-inbox"),
    _case("task-inbox-reach-idle", "C-021 witness", witness="NeverIdle", model="task-inbox"),
    _case("task-inbox-reach-read", "C-021 witness", witness="NeverRead", model="task-inbox"),
    _case("task-inbox-reach-cut", "C-021 witness", witness="NeverCut", model="task-inbox"),
    _case("peer-snapshot-current", "C-065 source snapshots", model="peer-snapshot"),
    _case("peer-snapshot-scope", "C-065 wrong scope", ("AllowInbox",), "AllowedScope", model="peer-snapshot"),
    _case("peer-snapshot-parent", "C-065 linked parent", ("FollowRoot",), "Directory", model="peer-snapshot"),
    _case("peer-snapshot-owner", "C-065 device mismatch", ("IgnoreDevice",), "Owner", model="peer-snapshot"),
    _case("peer-snapshot-retired", "C-065 stale transfer", ("AfterClose",), "Live", model="peer-snapshot"),
    _case("peer-snapshot-change", "C-065 changed bytes", ("TrustSize",), "Original", model="peer-snapshot"),
    _case("peer-snapshot-range", "C-065 offset", ("SkipRange",), "Bounded", model="peer-snapshot"),
    _case("peer-snapshot-cleanup", "C-065 replaced file removed", ("RemoveReplacement",), "Preserve", model="peer-snapshot"),
    _case("peer-snapshot-block", "C-065 unavailable transfer", ("RejectGood",), "Available", model="peer-snapshot"),
    _case("peer-snapshot-reach-task", "C-065 task file", witness="NeverTask", model="peer-snapshot"),
    _case("peer-snapshot-reach-project", "C-065 project file", witness="NeverProject", model="peer-snapshot"),
    _case("peer-snapshot-reach-release", "C-065 cleanup", witness="NeverReleased", model="peer-snapshot"),
    _case("peer-snapshot-reach-expiry", "C-065 expired", witness="NeverExpired", model="peer-snapshot"),
    _case("trace-projection-current", "C-012/C-061 diagnostic reads", model="trace-projection"),
    _case("trace-projection-cli", "C-061 raw CLI", ("RawCLI",), "Private", model="trace-projection"),
    _case("trace-projection-phone", "C-061 raw phone", ("RawPhone",), "Private", model="trace-projection"),
    _case("trace-projection-http", "C-061 raw HTTP", ("RawHTTP",), "Private", model="trace-projection"),
    _case("trace-projection-clip", "C-061 late redaction", ("ClipFirst",), "Private", model="trace-projection"),
    _case("trace-projection-mutated", "C-012 source changed", ("RewriteStore",), "Original", model="trace-projection"),
    _case("trace-projection-text", "C-012 plain text lost", ("LoseText",), "Ordinary", model="trace-projection"),
    _case("trace-projection-thread", "C-012 wrong owner", ("MixOwner",), "Scoped", model="trace-projection"),
    _case("trace-projection-split", "C-012 changed snapshot", ("SplitSnapshot",), "Snapshot", model="trace-projection"),
    _case("trace-projection-legacy", "C-012 invented generation", ("InventGeneration",), "Attribution", model="trace-projection"),
    _case("trace-projection-known", "C-012 lost generation", ("DropGeneration",), "Attribution", model="trace-projection"),
    _case("trace-projection-error", "C-012 partial read", ("HideFailure",), "Failure", model="trace-projection"),
    _case("trace-projection-reach-cli", "C-012 known generation", witness="NeverCLI", model="trace-projection"),
    _case("trace-projection-reach-http", "C-012 legacy generation", witness="NeverHTTP", model="trace-projection"),
    _case("trace-projection-reach-phone", "C-061 phone history", witness="NeverPhone", model="trace-projection"),
    _case("trace-projection-reach-hidden", "C-061 hidden checkpoint", witness="NeverHidden", model="trace-projection"),
    _case("vision-labels-current", "C-028 vision labels", model="vision-labels"),
    _case("vision-labels-generic", "C-028 missed photo", ("DropGeneric",), "Inferred", model="vision-labels"),
    _case("vision-labels-png", "C-028 false claim", ("ForcePNG",), "Inferred", model="vision-labels"),
    _case("vision-labels-text", "C-028 document", ("TrustSuffix",), "Explicit", model="vision-labels"),
    _case("vision-labels-reload", "C-028 replay", ("Reclassify",), "Stable", model="vision-labels"),
    _case("vision-labels-reach-direct", "C-028 UTI", witness="NeverDirect", model="vision-labels"),
    _case("vision-labels-reach-paired", "C-028 paired file", witness="NeverPaired", model="vision-labels"),
    _case("upload-publication-current", "C-004 bounded upload", model="upload-publication"),
    _case("upload-publication-link", "C-004 link", ("FollowLink",), "Inside", model="upload-publication"),
    _case("upload-publication-overwrite", "C-004 collision", ("ReplaceEntry",), "Preserved", model="upload-publication"),
    _case("upload-publication-trim", "C-004 exact name", ("TrimName",), "Identity", model="upload-publication"),
    _case("upload-publication-swapped", "C-004 changed target", ("SkipReadback",), "Receipt", model="upload-publication"),
    _case("upload-publication-short", "C-004 incomplete bytes", ("IgnoreCopy",), "Receipt", model="upload-publication"),
    _case("upload-publication-store", "C-004 metadata", ("IgnoreStore",), "Receipt", model="upload-publication"),
    _case("upload-publication-leak", "C-004 stranded file", ("LeakFile",), "Cleanup", model="upload-publication"),
    _case("upload-publication-remove", "C-004 wrong deletion", ("DeleteOther",), "Preserved", model="upload-publication"),
    _case("upload-publication-block", "C-004 valid file refused", ("BlockSuccess",), "Published", model="upload-publication"),
    _case("upload-publication-reach-link", "C-004 new name", witness="NeverRetryName", model="upload-publication"),
    _case("upload-publication-reach-store", "C-004 rollback", witness="NeverRollback", model="upload-publication"),
    _case("upload-publication-reach-peer", "C-004 parent changed", witness="NeverSwap", model="upload-publication"),
    _case("staged-input-current", "C-028 staged puts", model="staged-input"),
    _case("staged-input-early", "C-028 early removal", ("EarlyDrop",), "Retryable", model="staged-input"),
    _case("staged-input-concurrent", "C-028 competing batches", ("Concurrent",), "Exclusive", model="staged-input"),
    _case("staged-input-other", "C-028 unrelated put", ("DropOther",), "Unrelated", model="staged-input"),
    _case("staged-input-held", "C-028 stranded claim", ("KeepClaim",), "Released", model="staged-input"),
    _case("staged-input-destination", "C-028 missing conversation", ("SkipDestination",), "Admitted", model="staged-input"),
    _case("staged-input-shape", "C-028 invalid delivery", ("SkipShape",), "Admitted", model="staged-input"),
    _case("staged-input-reach-retry", "C-028 second attempt", witness="NeverRetry", model="staged-input"),
    _case("staged-input-reach-take", "C-028 companion after refusal", witness="NeverTake", model="staged-input"),
    _case("staged-input-reach-accepted", "C-028 delivery", witness="NeverAccepted", model="staged-input"),
    _case("vision-current", "C-028 original input", model="vision-input"),
    _case("vision-header", "C-028 truncated body", ("MagicOnly",), "Decoded", model="vision-input"),
    _case("vision-label", "C-028 conflicting MIME", ("IgnoreLabel",), "Decoded", model="vision-input"),
    _case("vision-swap", "C-028 replaced bytes", ("IgnoreSwap",), "Original", model="vision-input"),
    _case("vision-consume", "C-028 unavailable input", ("ConsumeBad",), "KeepOwners", model="vision-input"),
    _case("vision-rewrite", "C-028 changed input", ("Rewrite",), "Original", model="vision-input"),
    _case("vision-alias", "C-028 shared identity", ("ReuseID",), "PerSend", model="vision-input"),
    _case("vision-caption", "C-028 caption lost", ("LoseCaption",), "KeepCaption", model="vision-input"),
    _case("vision-early", "C-028 partial upload", ("PublishEarly",), "NoPartial", model="vision-input"),
    _case("vision-block", "C-028 valid input refused", ("BlockGood",), "Available", model="vision-input"),
    _case("vision-parent", "C-028 linked media directory", ("FollowParent",), "PrivateTree", model="vision-input"),
    _case("vision-reach-queue", "C-028 queue", witness="NeverQueue", model="vision-input"),
    _case("vision-reach-edit", "C-028 edit", witness="NeverEdit", model="vision-input"),
    _case("vision-reach-caption", "C-028 historical fallback", witness="NeverCaption", model="vision-input"),
    _case("vision-reach-refusal", "C-028 OCR refusal", witness="NeverRefuse", model="vision-input"),
    _case("vision-reach-reject", "C-028 invalid input", witness="NeverReject", model="vision-input"),
    _case("image-recover-current", "C-051 restore", model="image-recovery"),
    _case("image-recover-sibling", "C-051 later card hides a valid result", ("LatestOnly",), "Available", model="image-recovery"),
    _case("image-recover-stage", "C-051 invalid reference", ("TrustStage",), "Bound", model="image-recovery"),
    _case("image-recover-ref", "C-051 missing bytes", ("TrustRef",), "Present", model="image-recovery"),
    _case("image-recover-call", "C-051 foreign attempt", ("IgnoreCall",), "Bound", model="image-recovery"),
    _case("image-recover-replay", "C-051 duplicate POST", ("Replay",), "NoReplay", model="image-recovery"),
    _case("image-recover-hash", "C-051 changed bytes", ("IgnoreDigest",), "Original", model="image-recovery"),
    _case("image-recover-legacy", "C-051 legacy decode", ("AssumeLegacy",), "Present", model="image-recovery"),
    _case("image-recover-reject", "C-051 intact legacy", ("RejectLegacy",), "Available", model="image-recovery"),
    _case("image-recover-link", "C-051 replaced file", ("FollowLink",), "Present", model="image-recovery"),
    _case("image-recover-reach-command", "C-051 command", witness="NeverCommand", model="image-recovery"),
    _case("image-recover-reach-tool", "C-051 tool", witness="NeverTool", model="image-recovery"),
    _case("image-recover-reach-legacy", "C-051 legacy", witness="NeverLegacy", model="image-recovery"),
    _case("image-recover-reach-refusal", "C-051 refusal", witness="NeverRefused", model="image-recovery"),
    _case("legacy-delete-current", "C-064 delete", model="legacy-deletion"),
    _case("legacy-delete-silent", "C-064 retained row", ("TrustWrite",), "Clean", model="legacy-deletion"),
    _case("legacy-delete-lookup", "C-064 unknown schema", ("IgnoreLookup",), "Known", model="legacy-deletion"),
    _case("legacy-delete-rollback", "C-064 partial failure", ("LoseRollback",), "Atomic", model="legacy-deletion"),
    _case("legacy-delete-owner", "C-064 wrong owner", ("WrongOwner",), "Unrelated", model="legacy-deletion"),
    _case("legacy-delete-retained", "C-064 retained owner", ("TrustOwner",), "Clean", model="legacy-deletion"),
    _case("legacy-delete-reach-thread", "C-064 thread", witness="NeverThread", model="legacy-deletion"),
    _case("legacy-delete-reach-project", "C-064 project", witness="NeverProject", model="legacy-deletion"),
    _case("legacy-delete-reach-empty", "C-064 no threads", witness="NeverEmpty", model="legacy-deletion"),
    _case("legacy-delete-reach-rollback", "C-064 rollback", witness="NeverRollback", model="legacy-deletion"),
    _case("legacy-omit-current", "C-064 legacy rows", model="legacy-omission"),
    _case("legacy-omit-scope", "C-064 project-linked row", ("ScopeOnly",), "Filtered", model="legacy-omission"),
    _case("legacy-omit-silent", "C-064 ignored delete", ("TrustDelete",), "NoLeak", model="legacy-omission"),
    _case("legacy-omit-other", "C-064 unrelated row", ("DropOthers",), "Kept", model="legacy-omission"),
    _case("legacy-omit-source", "C-064 live data", ("EditSource",), "SourceUntouched", model="legacy-omission"),
    _case("legacy-omit-error", "C-064 SQL failure", ("PublishOnError",), "ErrorStops", model="legacy-omission"),
    _case("legacy-omit-reach-full", "C-064 full restore", witness="NeverFull", model="legacy-omission"),
    _case("legacy-omit-reach-project", "C-064 project restore", witness="NeverProject", model="legacy-omission"),
    _case("legacy-omit-reach-empty", "C-064 absent tables", witness="NeverEmpty", model="legacy-omission"),
    _case("legacy-omit-reach-refusal", "C-064 refused", witness="NeverRefused", model="legacy-omission"),
    _case("disclosure-current", "C-022 visible work", model="work-disclosure"),
    _case("disclosure-count", "C-022 invisible row", ("CountHidden",), "CorrectCount", model="work-disclosure"),
    _case("disclosure-find", "C-022 unreachable hit", ("FindHidden",), "ReachableHit", model="work-disclosure"),
    _case("disclosure-failed", "C-022 refused tool", ("MissFailure",), "FailureMarked", model="work-disclosure"),
    _case("disclosure-choice", "C-022 lost toggle", ("LoseChoice",), "PreserveChoice", model="work-disclosure"),
    _case("disclosure-action", "C-022 hidden input", ("HideAction",), "HumanReachable", model="work-disclosure"),
    _case("disclosure-reach-single", "C-022 one thought", witness="NeverSingle", model="work-disclosure"),
    _case("disclosure-reach-failed", "C-022 error hit", witness="NeverFailed", model="work-disclosure"),
    _case("disclosure-reach-updated", "C-022 updated", witness="NeverUpdated", model="work-disclosure"),
    _case("disclosure-reach-multi", "C-022 multiple rows", witness="NeverMulti", model="work-disclosure"),
    _case("intent-current", "C-016 inbox intent", model="inbox-intent"),
    _case("intent-back", "C-016 Back before retry", ("ForgetBack",), "BackStays", model="inbox-intent"),
    _case("intent-switch", "C-016 explicit PC", ("ForgetSwitch",), "SwitchStays", model="inbox-intent"),
    _case("intent-retry", "C-016 retry after switch", ("ResetOnRetry",), "SwitchStays", model="inbox-intent"),
    _case("intent-detail", "C-016 retry from detail", ("DropDetail",), "KeepsDetail", model="inbox-intent"),
    _case("intent-reach-resume", "C-016 cold resume", witness="NeverResume", model="inbox-intent"),
    _case("intent-reach-back", "C-016 Back", witness="NeverBack", model="inbox-intent"),
    _case("intent-reach-switch", "C-016 selected inbox", witness="NeverSwitch", model="inbox-intent"),
    _case("back-current", "C-015 visible layers", model="back-dispatch"),
    _case("back-removed", "C-015 resurrected layer", ("RestoreRemoved",), "OnlyVisible", model="back-dispatch"),
    _case("back-double", "C-015 multiple pops", ("PopTwice",), "OneLayer", model="back-dispatch"),
    _case("back-unknown", "C-015 unknown reply", ("TrustUnknown",), "ExplicitRoot", model="back-dispatch"),
    _case("back-expired", "C-015 expired root", ("AcceptExpired",), "OwnRequest", model="back-dispatch"),
    _case("back-stale", "C-015 stale gesture", ("CacheStart",), "CurrentLayer", model="back-dispatch"),
    _case("back-reach-root", "C-015 explicit exit", witness="NeverRoot", model="back-dispatch"),
    _case("back-reach-overlay", "C-015 dismiss top", witness="NeverOverlay", model="back-dispatch"),
    _case("back-reach-late", "C-015 late reply", witness="NeverLate", model="back-dispatch"),
    _case("back-reach-unmount", "C-015 removed layer", witness="NeverUnmount", model="back-dispatch"),
    _case("binding-current", "C-052 managed ancestors", model="task-binding"),
    _case("binding-create", "C-052 linked creation", ("FollowCreate",), "NoRedirectedCreate", model="task-binding"),
    _case("binding-read", "C-052 linked read", ("FollowRead",), "NoRedirectedRead", model="task-binding"),
    _case("binding-delete", "C-052 linked cleanup", ("FollowDelete",), "NoRedirectedDelete", model="task-binding"),
    _case("binding-moved", "C-052 old project cleanup", ("DeleteMoved",), "MovedSurvives", model="task-binding"),
    _case("binding-external", "C-052 selected root cleanup", ("DeleteExternal",), "ExternalSurvives", model="task-binding"),
    _case("binding-reach-owned", "C-052 delete owned", witness="NeverOwned", model="task-binding"),
    _case("binding-reach-moved", "C-052 move", witness="NeverMoved", model="task-binding"),
    _case("binding-reach-redirect", "C-052 replaced parent", witness="NeverRedirect", model="task-binding"),
    _case("binding-reach-external", "C-052 explicit root", witness="NeverExternal", model="task-binding"),
    _case("fence-current", "C-032 source and copy", model="fence-source"),
    _case("fence-loss", "C-032 discarded token text", ("TrustTokens",), "ExactSource", model="fence-source"),
    _case("fence-header", "C-032 styled copy", ("CopyPaint",), "ClickSnapshot", model="fence-source"),
    _case("fence-late", "C-032 late clipboard", ("OldReceipt",), "CurrentReceipt", model="fence-source"),
    _case("fence-timer", "C-032 stale expiry", ("OldExpiry",), "FullInterval", model="fence-source"),
    _case("fence-reach-append", "C-032 streaming", witness="NeverAppended", model="fence-source"),
    _case("fence-reach-repeat", "C-032 repeated copy", witness="NeverRepeated", model="fence-source"),
    _case("fence-reach-order", "C-032 reordered replies", witness="NeverOutOfOrder", model="fence-source"),
    _case("file-transfer-current", "C-020 chunk ownership", model="file-transfer"),
    _case("file-transfer-revision", "C-020 same-size edit", ("IgnoreRevision",), "SameRevision", model="file-transfer"),
    _case("file-transfer-root", "C-020 root switch", ("IgnoreRoot",), "SameRoot", model="file-transfer"),
    _case("file-transfer-gap", "C-020 skipped bytes", ("AcceptGap",), "Contiguous", model="file-transfer"),
    _case("file-transfer-late", "C-020 late completion", ("PublishLate",), "NoLateDelivery", model="file-transfer"),
    _case("file-transfer-page", "C-020 abandoned listing", ("KeepPaging",), "NoMorePages", model="file-transfer"),
    _case("file-transfer-reach-complete", "C-020 full bytes", witness="NeverComplete", model="file-transfer"),
    _case("file-transfer-reach-legacy", "C-020 legacy peer", witness="NeverLegacy", model="file-transfer"),
    _case("file-transfer-reach-cancel", "C-020 progress cancellation", witness="NeverCancel", model="file-transfer"),
    _case("file-transfer-reach-reject", "C-020 edit refused", witness="NeverReject", model="file-transfer"),
    _case("memory-move-current", "C-025 move", model="memory-move"),
    _case("memory-move-alias", "C-025 aliased copy", ("FollowAlias",), "Preserved", model="memory-move"),
    _case("memory-move-temp", "C-025 occupied temporary", ("ReuseTemp",), "NoTempReuse", model="memory-move"),
    _case("memory-move-text", "C-025 incomplete copy", ("SkipCoverage",), "ExactText", model="memory-move"),
    _case("memory-move-order", "C-025 premature deletion", ("DeleteFirst",), "Preserved", model="memory-move"),
    _case("memory-move-partial", "C-025 partial receipt", ("HidePartial",), "PartialVisible", model="memory-move"),
    _case("memory-move-reach-new", "C-025 new copy", witness="NeverMoved", model="memory-move"),
    _case("memory-move-reach-existing", "C-025 reuse", witness="NeverRetry", model="memory-move"),
    _case("memory-move-reach-partial", "C-025 partial delete", witness="NeverPartial", model="memory-move"),
    _case("memory-move-reach-both", "C-025 failed cleanup", witness="NeverBoth", model="memory-move"),
    _case("project-edit-current", "C-026 edit project", model="project-edit"),
    _case("project-edit-trim", "C-026 sibling", ("TrimPath",), "ExactSelection", model="project-edit"),
    _case("project-edit-early", "C-026 partial write", ("CommitFirst",), "PrepareFirst", model="project-edit"),
    _case("project-edit-resend", "C-026 stale draft", ("Resend",), "KeepConcurrent", model="project-edit"),
    _case("project-edit-late", "C-026 obsolete save", ("LateReply",), "OwnReply", model="project-edit"),
    _case("project-edit-reach-selected", "C-026 exact path", witness="NeverSelected", model="project-edit"),
    _case("project-edit-reach-refusal", "C-026 refusal", witness="NeverRefused", model="project-edit"),
    _case("project-edit-reach-reopen", "C-026 reopen", witness="NeverReopened", model="project-edit"),
    _case("description-current", "C-038 conditional project write", model="project-description"),
    _case("description-args", "C-038 ambiguous target", ("LooseArgs",), "ExactArgs", model="project-description"),
    _case("description-origin", "C-038 automatic turn", ("AnyOrigin",), "HumanOnly", model="project-description"),
    _case("description-owner", "C-038 lost ownership", ("IgnoreOwner",), "StillOwned", model="project-description"),
    _case("description-stale", "C-038 stale snapshot", ("BlindWrite",), "NoLostEdit", model="project-description"),
    _case("description-confirm", "C-038 missing approval", ("SkipConsent",), "Confirmed", model="project-description"),
    _case("description-history", "C-038 missing archive", ("SkipArchive",), "RollbackAvailable", model="project-description"),
    _case("description-silent", "C-038 missed revision", ("SilentWrite",), "SidebarFresh", model="project-description"),
    _case("description-reach-save", "C-038 published", witness="NeverSaved", model="project-description"),
    _case("description-reach-conflict", "C-038 concurrent change", witness="NeverConflict", model="project-description"),
    _case("translation-current", "C-049 response ownership", model="selection-translation"),
    _case("translation-retain", "C-049 retained panel", ("RetainPanel",), "FreshPanel", model="selection-translation"),
    _case("translation-late", "C-049 late result", ("ShowLate",), "FreshPanel", model="selection-translation"),
    _case("translation-cancel", "C-049 publication race", ("IgnoreCancel",), "MatchingWins", model="selection-translation"),
    _case("translation-other", "C-049 foreign cancel", ("CancelAny",), "UnrelatedSafe", model="selection-translation"),
    _case("translation-closed", "C-049 closed link", ("PublishClosed",), "ClosedSilent", model="selection-translation"),
    _case("translation-reach-cancel", "C-049 cancelled", witness="NeverCancelled", model="selection-translation"),
    _case("translation-reach-late", "C-049 rebind", witness="NeverLate", model="selection-translation"),
    _case("translation-reach-close", "C-049 closed", witness="NeverClosed", model="selection-translation"),
    _case("quote-current", "C-011 wire framing", model="quoted-payload"),
    _case("quote-note", "C-011 note ordering", ("NoteBeforeQuote",), "NoteFollowsQuote", model="quoted-payload"),
    _case("quote-nested", "C-011 nested role", ("ScanInside",), "OnlyOuter", model="quoted-payload"),
    _case("quote-collision", "C-011 literal escape", ("CollapseEscape",), "LiteralIntact", model="quoted-payload"),
    _case("quote-partial", "C-011 inline code", ("AcceptPartial",), "PlainIntact", model="quoted-payload"),
    _case("quote-reach-legacy", "C-011 old nested text", witness="NeverQuoted", model="quoted-payload"),
    _case("quote-reach-literal", "C-011 spaces", witness="NeverLiteral", model="quoted-payload"),
    _case("quote-reach-plain", "C-011 ordinary text", witness="NeverPlain", model="quoted-payload"),
    _case("prediction-current", "C-039 draft admission", model="composer-prediction"),
    _case("prediction-trim", "C-039 whitespace draft", ("TrimInput",), "PreservesInput", model="composer-prediction"),
    _case("prediction-context", "C-039 quote or file", ("IgnoreContext",), "PreservesInput", model="composer-prediction"),
    _case("prediction-reset", "C-039 stale suggestion", ("SkipReset",), "OnlyCurrent", model="composer-prediction"),
    _case("prediction-old", "C-039 late reply", ("AcceptOld",), "OnlyCurrent", model="composer-prediction"),
    _case("prediction-send", "C-039 insertion sends", ("AutoSend",), "InsertOnly", model="composer-prediction"),
    _case("prediction-reach-insert", "C-039 insertion", witness="NeverInsert", model="composer-prediction"),
    _case("prediction-reach-chip", "C-039 fresh chip", witness="NeverNewChip", model="composer-prediction"),
    _case("prediction-reach-edit", "C-039 late edit", witness="NeverLateEdit", model="composer-prediction"),
    _case("draft-current", "C-033 marker protocol", model="composer-draft"),
    _case("draft-refusal", "C-033 retry lost planning", ("DropRefusedScope",), "NoWiderRetry", model="composer-draft"),
    _case("draft-reopen-mode", "C-033 reopen lost planning", ("IgnoreStoredScope",), "NoWiderRetry", model="composer-draft"),
    _case("draft-empty-edit", "C-033 editing dropped planning", ("ResetOnEdit",), "NoWiderRetry", model="composer-draft"),
    _case("draft-reach-saved-edit", "C-033 reopened after editing", witness="NeverResavedScope", model="composer-draft"),
    _case("draft-reach-block", "C-033 planning retry blocked", witness="NeverProtectedRetry", model="composer-draft"),
    _case("draft-reach-return", "C-033 planning restored", witness="NeverReturnToPlan", model="composer-draft"),
    _case("draft-late", "C-033 delayed generation", ("LateReceipt",), "PreserveEdit", model="composer-draft"),
    _case("draft-clearing", "C-033 edit during delete", ("KeepClearing",), "UnlockEdit", model="composer-draft"),
    _case("draft-reach-put-edit", "C-033 edit during PUT", witness="NeverEditedPut", model="composer-draft"),
    _case("draft-reach-clear-edit", "C-033 edit during DELETE", witness="NeverEditedClear", model="composer-draft"),
    _case("draft-lock", "C-033 failed marker traps retry", ("KeepMarker",), "RetryEditable", model="composer-draft"),
    _case("draft-stale", "C-033 stale revision", ("BlindRetry",), "RetryFenced", model="composer-draft"),
    _case("draft-early", "C-033 premature delete", ("EarlyClear",), "ClearAfterAck", model="composer-draft"),
    _case("draft-replay", "C-033 automatic resend", ("ReplaySend",), "NoDuplicate", model="composer-draft"),
    _case("draft-reach-retry", "C-033 editing retry", witness="NeverRetry", model="composer-draft"),
    _case("draft-reach-lost", "C-033 lost marker ACK", witness="NeverLostAck", model="composer-draft"),
    _case("draft-reach-reload", "C-033 recovery", witness="NeverRecovered", model="composer-draft"),
    _case("draft-reach-clear", "C-033 acknowledged", witness="NeverCleared", model="composer-draft"),
    _case("inbox-current", "C-007 concurrent completion", model="inbox-completion"),
    _case("inbox-stale", "C-007 delayed More", ("BlindPage",), "KeepsNewer", model="inbox-completion"),
    _case("inbox-read", "C-023 lost read", ("DropReadFence",), "ReadStaysRead", model="inbox-completion"),
    _case("inbox-reset", "C-007 stale host", ("IgnoreReset",), "ResetFencesPage", model="inbox-completion"),
    _case("inbox-pin", "C-007 frozen row", ("PinCurrent",), "AcceptsLater", model="inbox-completion"),
    _case("inbox-reach-stale", "C-007 stale reply", witness="NeverStalePage", model="inbox-completion"),
    _case("inbox-reach-later", "C-007 newer reply", witness="NeverLaterPage", model="inbox-completion"),
    _case("dispatch-current", "C-048 SSE dispatch", model="speech-dispatch"),
    _case("dispatch-late", "C-048 buffered after cancel", ("CheckOnlyOnRead",), "NoLateDispatch", model="speech-dispatch"),
    _case("dispatch-cr", "C-048 trailing CR", ("DelayFinalCR",), "CompleteAtEnd", model="speech-dispatch"),
    _case("dispatch-split", "C-048 double counted CRLF", ("CountSplitLF",), "NoPrematureDone", model="speech-dispatch"),
    _case("dispatch-reach-abort", "C-048 buffered abort", witness="NeverCoalescedAbort", model="speech-dispatch"),
    _case("dispatch-reach-cr", "C-048 final CR", witness="NeverFinalCR", model="speech-dispatch"),
    _case("pcm-current", "C-048 bounded playback and fair settlement", model="streaming-playback"),
    *(_case("pcm-" + name, "C-048 " + switch, (switch,), invariant, model="streaming-playback")
      for name, switch, invariant in (
          ("buffer", "BufferUntilEOF", "FirstChunkStartsBeforeEOF"),
          ("overflow", "UnboundedQueue", "QueueBounded"),
          ("headers", "ReleaseAtHeaders", "SourceOwnsLease"),
          ("cancel", "IgnoreCancellation", "CancelledClosesSource"),
          ("revoke", "IgnoreRevocation", "RevokedClosesSource"),
          ("queued", "KeepQueuedOnStop", "TerminalQueueIsEmpty"),
          ("late", "AcceptLateChunk", "TerminalQueueIsEmpty"),
          ("watch", "ReleaseWatchAtEOF", "TailRetainsAuthority"),
          ("expiry", "ReleaseWatchAtEOF", "TailRevocationClearsQueue"),
          ("lost", "LosePlayedFrame", "FrameConservation"),
          ("owner", "FinishEarly", "PlaybackOwnsQueue"),
          ("finish", "FinishEarly", "FinishedAfterDrain"))),
    *(_case("pcm-reach-" + name, "C-048 " + witness, witness=witness, model="streaming-playback")
      for name, witness in (("early", "NeverEarlyPlayback"), ("full", "NeverBackpressure"),
                            ("pending", "NeverCancelledPendingRead"), ("revoke", "NeverRevokedQueuedAudio"),
                            ("drain", "NeverDrainAfterClose"), ("expiry", "NeverRevokedQueuedTail"),
                            ("finish", "NeverFinished"))),
    _case("schedule-fire-admission-current", "claim the observed cadence and its receipt together", model="schedule-fire-admission"),
    *(_case("schedule-fire-admission-" + name, source, (switch,), invariant, model="schedule-fire-admission")
      for name, source, switch, invariant in (
        ("stale-claim", "an older destination starts after the user changed the schedule", "StaleClaim", "ClaimOwnsObservedSchedule"),
        ("stale-skip", "a busy old destination advances the edited cadence", "StaleSkip", "SkipOwnsObservedSchedule"),
        ("split-claim", "a running receipt commits before a failed cadence update", "SplitClaim", "NoClaimOnFailedAdvance"),
        ("split-skip", "cadence advances while the skipped receipt fails to commit", "SplitSkip", "NoAdvanceOnFailedSkipReceipt"),
        ("ignore-count", "a schedule fires again after its last allowed run", "IgnoreLimit", "RespectsRunLimit"),
        ("ignore-deadline", "a schedule fires at or beyond its end time", "IgnoreDeadline", "RespectsDeadline"),
    )),
    *(_case("schedule-fire-admission-reach-" + name, "schedule fire reachability", witness=witness, model="schedule-fire-admission")
      for name, witness in (
        ("run-now", "NeverRunNowBeforeDue"), ("edit-refused", "NeverEditRefused"),
        ("close-refused", "NeverCloseRefused"), ("skip-then-fire", "NeverSkipThenFire"),
        ("failure-then-fire", "NeverFailureThenFire"), ("last-fire-running", "NeverLastFireStillRunning"),
        ("expired-without-fire", "NeverExpiredWithoutFire"),
    )),
    _case("one-shot-busy-boundary-contract", "check a design that retains the active slot until actual admission", model="one-shot-busy-boundary"),
    *(_case("one-shot-busy-boundary-" + name, source, (switch,), invariant, model="one-shot-busy-boundary")
      for name, source, switch, invariant in (
        ("consumed-before-busy", "former behavior loses the one-shot after an ordinary turn wins the slot", "ConsumeOnClaim", "BusyDoesNotConsumeOneShot"),
        ("rearm-after-cancel", "a naive retry undoes an accepted cancellation", "RearmAfterCancel", "CancellationSurvivesBusy"),
        ("rearm-over-capacity", "a naive retry takes back a slot already assigned to another schedule", "RearmOverCapacity", "WithinScheduleCapacity"),
        ("restart-keeps-claim", "a stale reservation prevents the replacement from claiming the armed wait", "KeepClaimOnRestart", "RestartReleasesUnbound"),
    )),
    *(_case("one-shot-busy-boundary-reach-" + name, "one-shot admission reachability", witness=witness, model="one-shot-busy-boundary")
      for name, witness in (
        ("retry", "NeverBusyRetried"), ("cancel", "NeverBusyCancelled"),
        ("reuse-slot", "NeverAnotherAfterBind"), ("remain-armed", "NeverLateBusyRearms"),
        ("restart", "NeverRestartReleases"),
        ("restart-then-bind", "NeverBindsAfterRestart"),
    )),
    _case("human-continue-target-current", "a decision owns the specific pause the person saw", model="human-continue-target"),
    *(_case("human-continue-target-" + name, source, (switch,), invariant, model="human-continue-target")
      for name, source, switch, invariant in (
        ("old-turn", "a delayed decision reaches a replacement turn", "IgnoreTurn", "DecisionMatchesTurn"),
        ("old-pause", "a delayed decision answers the next pause on the same turn", "IgnorePause", "DecisionMatchesPause"),
        ("stop", "a Continue request wins after an acknowledged Stop", "IgnoreStop", "StopPrecedesDecision"),
    )),
    *(_case("human-continue-target-reach-" + name, "Continue decision reachability", witness=witness, model="human-continue-target")
      for name, witness in (
        ("accept", "NeverExactAccepted"), ("old-turn", "NeverStaleTurnRefused"),
        ("old-pause", "NeverStalePauseRefused"), ("stop", "NeverStopRefused"),
    )),
    _case("idle-work-admission-current", "exit and work admission agree on the same engine state", model="idle-work-admission"),
    *(_case("idle-work-admission-" + name, source, (switch,), invariant, model="idle-work-admission")
      for name, source, switch, invariant in (
        ("preparing", "an accepted request is still preparing its turn", "IgnorePreparingAdmission", "PreparedWorkKeepsEngine"),
        ("old-sample", "a fresh turn starts after the idle sample", "IgnoreAdmissionEpoch", "NewTurnInvalidatesIdleSample"),
        ("restore-sample", "backup restoration changes owners after the idle sample", "IgnoreRestoreEpoch", "NewTurnInvalidatesIdleSample"),
        ("finalizing", "the terminal write outlives runtime release", "IgnoreFinalizingTurn", "TerminalWritesKeepEngine"),
        ("after-exit", "work is admitted after the idle decision commits", "AdmitAfterIdle", "IdleClosesWorkAdmission"),
    )),
    *(_case("idle-work-admission-reach-" + name, "idle work reachability", witness=witness, model="idle-work-admission")
      for name, witness in (
        ("http", "NeverPrepareHTTP"), ("schedule", "NeverPrepareSchedule"),
        ("restore", "NeverPrepareRestore"),
        ("finished", "NeverFinishBeforeExit"), ("reevaluate", "NeverReevaluateAfterRefusal"),
    )),
    _case("client-turn-progress-current", "durable events own client turn progress", model="client-turn-progress"),
    *(_case("client-turn-progress-" + name, source, (switch,), invariant, model="client-turn-progress")
      for name, source, switch, invariant in (
        ("fresh-pause", "a late Retry acknowledgement clears a newly reached human pause", "AckClearsFreshPause", "NewPauseRemainsActionable"),
        ("rewound", "a late Retry acknowledgement revives a deleted turn", "AckRevivesRewoundTurn", "RetryDoesNotReviveRewoundTurn"),
        ("terminal", "a Retry acknowledgement undoes an already stored terminal", "AckRevivesTerminal", "RetryReceiptDoesNotUndoTerminal"),
        ("old-watch", "a historical phone Watch row overwrites current status", "HistoricalWatchOverwritesCurrent", "HistoricalWatchPreservesCurrent"),
        ("worker-before-terminal", "a newer worker receipt masks the current manager terminal", "WorkerOvertakesManagerTerminal", "WorkerDoesNotOutrankManagerTerminal"),
        ("old-attempt", "a delayed terminal from the old attempt closes a retry on the same turn", "HistoricalSameTurnOverwritesRetry", "OlderAttemptKeepsRetryRunning"),
    )),
    *(_case("client-turn-progress-reach-" + name, "client turn reachability", witness=witness, model="client-turn-progress")
      for name, witness in (
        ("ack-before-event", "NeverAcknowledgeBeforeResume"), ("ack-on-pause", "NeverAcknowledgeDuringPause"),
        ("ack-after-terminal", "NeverAcknowledgeAfterTerminal"),
        ("ack-after-rewind", "NeverAcknowledgeAfterReplacement"), ("historical-event", "NeverFoldOlderWhileCurrent"),
        ("manager-terminal", "NeverReachTerminalAfterWorker"), ("same-turn-attempt", "NeverFoldOlderAttempt"),
    )),
    _case("plan-mode-admission-current", "the runtime and its tool surface agree on the accepted plan revision", model="plan-mode-admission"),
    *(_case("plan-mode-admission-" + name, source, (switch,), invariant, model="plan-mode-admission")
      for name, source, switch, invariant in (
        ("stale-tools", "a turn prepared for execution starts after planning was enabled", "AdmitStaleSurface", "RunningUsesCommittedMode"),
        ("stale-plan", "implementation starts from a superseded saved plan", "AdmitStaleSurface", "ImplementUsesAcceptedPlan"),
        ("early-clear", "the planning flag is cleared before implementation owns the slot", "ClearBeforeClaim", "NoTentativeMode"),
        ("stale-rollback", "the losing implementation changes settings owned by a successor", "RollBackOverNewPlan", "FailedStartKeepsCurrentPlan"),
        ("late-draft", "an earlier save updates the approved draft after implementation starts", "WriteDraftAfterImplementation", "ImplementUsesAcceptedPlan"),
        ("late-marker", "an admitted implementation restarts before its start marker is durable", "DelayedImplementationMarker", "RestoredImplementationKeepsItsIdentity"),
    )),
    *(_case("plan-mode-admission-reach-" + name, "plan mode and draft reachability", witness=witness, model="plan-mode-admission")
      for name, witness in (("read-only", "NeverReadOnlyTurn"), ("implement", "NeverImplementation"),
                            ("mode-change", "NeverRefuseAfterModeChange"), ("plan-edit", "NeverRefuseAfterPlanEdit"),
                            ("save", "NeverPrepareWhileSaving"), ("restore", "NeverRestoreImplementation"))),
    _case("rewind-parked-current", "retire removed parked ownership with the committed edit", model="rewind-parked"),
    *(_case("rewind-parked-" + name, source, (switch,), invariant, model="rewind-parked")
      for name, source, switch, invariant in (
        ("early-detach", "a refused cut loses the still-owned parked registry", "DetachBeforeCommit", "FailedCutKeepsOwner"),
        ("removed-owner", "a committed cut leaves a registry attached to a removed turn", "KeepRemovedRegistry", "DeletedOwnerCannotRun"),
        ("retained-owner", "the cut detaches a parked registry owned by retained history", "DetachRetainedRegistry", "SurvivingOwnerCanContinue"),
        ("project-move", "a replacement commits in one project and claims the runtime in another", "MoveDuringEdit", "ProjectStableThroughClaim"),
    )),
    *(_case("rewind-parked-reach-" + name, "parked ownership and project reachability", witness=witness, model="rewind-parked")
      for name, witness in (("fresh", "NeverClaimAfterDetach"), ("failed", "NeverFailedCut"),
                            ("retained", "NeverRetainedOwnerClaim"), ("move", "NeverMoveAfterClaim"))),
    _case("ask-batch-current", "one human-answer slot for one manager tool batch", model="ask-batch"),
    _case("ask-batch-overwrite", "a parallel sibling steals the answer slot from the first waiter",
          ("AdmitEveryValidCall",), "EveryWaiterOwnsAnswerSlot", model="ask-batch"),
    _case("ask-batch-duplicate-card", "a parallel sibling publishes a second question in one batch",
          ("AdmitEveryValidCall",), "OnlyOneQuestionPublished", model="ask-batch"),
    _case("ask-batch-reach-answer", "one accepted question can finish after sibling refusal",
          witness="NeverRejectSiblingThenAnswer", model="ask-batch"),
    _case("ask-batch-reach-invalid-first", "a valid sibling can ask after an invalid call",
          witness="NeverValidCallAfterInvalid", model="ask-batch"),
    _case("ask-batch-restore-settled-call", "recovery admits an already rejected raw tool call ahead of the pending question",
          ("IncludeSettledRawCallOnRestore",), "EveryWaiterOwnsAnswerSlot", model="ask-batch"),
    _case("ask-batch-reach-restore-sibling", "the checkpoint keeps the valid question after a sibling was rejected",
          witness="NeverRestoreSecondAfterInvalidFirst", model="ask-batch"),
    _case("continue-pause-current", "one human decision settles the current tool-round pause", model="continue-pause"),
    _case("continue-pause-repeat", "a later click accepts again while the waiter is writing the first result",
          ("ReopenDrainedWaiter",), "OnlyOneDecision", model="continue-pause"),
    _case("continue-pause-overwrite", "a later click displaces the checkpoint's accepted decision",
          ("ReopenDrainedWaiter",), "CheckpointKeepsHumanDecision", model="continue-pause"),
    *(_case("continue-pause-reach-" + name, "pause decisions and handoff reachability", witness=witness, model="continue-pause")
      for name, witness in (("receive", "NeverContinueAfterReceive"), ("decline", "NeverDeclineCheckpoint"),
                            ("continue", "NeverContinueCheckpoint"))),
    _case("rewind-projection-current", "rewind removes owned rows in live and paged views", model="rewind-projection"),
    *(_case("rewind-projection-" + name, source, (switch,), invariant, model="rewind-projection")
      for name, source, switch, invariant in (
        ("owned-prefix", "live cut leaves a dropped turn's pre-input rows visible", "IgnoreOwnedRows", "OwnedRowsStayHidden"),
        ("stale-page", "an in-flight history page restores an already removed row", "ForgetOwnedRowsOnPage", "OwnedRowsStayHidden"),
        ("interleaved", "lowering the cut removes another turn's retained row", "CutContiguousPrefix", "RetainedInterleavingStaysVisible"),
        ("buffered-delta", "a buffered fragment from a removed turn is delivered after its rewind", "PaintBufferedRemovedDelta", "RemovedDeltaStaysHidden"),
        ("sparse-rail", "a sparse turn rail keeps a deleted turn that was outside the loaded transcript", "IgnoreTurnRailBounds", "TurnRailOmitsRemovedTurns"),
    )),
    *(_case("rewind-projection-reach-" + name, "rewind and page reachability", witness=witness, model="rewind-projection")
      for name, witness in (("page", "NeverPageAfterCut"), ("pending-page", "NeverCutWithPendingPage"),
                            ("delta", "NeverDrainBufferedDelta"), ("sparse-rail", "NeverSparseRailAfterCut"))),
    _case("phone-watch-replay-current", "initial watch and reconnect apply pushes after their snapshot", model="phone-watch-replay"),
    *(_case("phone-watch-replay-" + name, source, (switch,), invariant, model="phone-watch-replay")
      for name, source, switch, invariant in (
        ("old-ready", "an older ready snapshot overwrites a completion push", "ReadyOverwritesLive", "NewerCompletionWins"),
        ("lost-status", "the open buffer drops the owning turn on the push", "DiscardPushStatus", "NewerTurnIdentityWins"),
        ("restart-tail", "reconnecting from the tail skips the cut", "ReconnectFromTail", "DeletedInputStaysHidden"),
        ("truncated-replay", "merging a truncated resume page keeps old removed rows", "MergeTruncatedReplay", "DeletedInputStaysHidden"),
        ("delta-order", "a buffered pre-cut fragment is moved behind the replacement", "ReplayBufferedDeltasLast", "DeletedFragmentStaysHidden"),
        ("followup-snapshot", "an older queue snapshot arrives after a newer one", "AcceptOlderFollowupSnapshot", "CurrentFollowupSnapshotWins"),
    )),
    *(_case("phone-watch-replay-reach-" + name, "watch and reconnect reachability", witness=witness, model="phone-watch-replay")
      for name, witness in (("before-ready", "NeverLiveBeforeReady"), ("after-ready", "NeverLiveAfterReady"),
                            ("rewind", "NeverResumeAcrossRewind"), ("page", "NeverPageAfterFallback"),
                            ("delta", "NeverBufferAcrossRewind"))),
    _case("queued-turn-admission-current", "queue consumption commits with the successor turn and input", model="queued-turn-admission"),
    _case("queued-turn-admission-crash", "a crash after dequeue and before the successor input loses the message",
          ("SplitQueueCommit",), "ReplacementRetainsInput", model="queued-turn-admission"),
    _case("queued-turn-admission-write", "a failed input write leaves an empty successor turn",
          ("SplitQueueCommit",), "FailedStartLeavesNoTurn", model="queued-turn-admission"),
    _case("queued-turn-admission-stale-successor", "an older drain consumes the queue after a successor stops",
          ("IgnoreSuccessor",), "StopKeepsQueue", model="queued-turn-admission"),
    _case("queued-turn-admission-busy-draft", "a refused ordinary send writes model history before claiming the turn",
          ("EagerOrdinaryWrite",), "BusyDraftStaysOutOfHistory", model="queued-turn-admission"),
    _case("queued-turn-admission-busy-report", "a refused report writes its input and report marker before claiming the turn",
          ("EagerHistoryReportWrite",), "BusyReportStaysOutOfHistory", model="queued-turn-admission"),
    _case("queued-turn-admission-report-marker-write", "a report marker write fails after the turn and input were saved",
          ("EagerHistoryReportWrite",), "RefusedReportLeavesNoTurn", model="queued-turn-admission"),
    *(_case("queued-turn-admission-reach-" + name, "queued input lifecycle reachability", witness=witness, model="queued-turn-admission")
      for name, witness in (("queued", "NeverRecoverQueued"), ("admitted", "NeverRecoverAdmitted"),
                            ("write-refused", "NeverRejectInputWrite"), ("stop", "NeverStopSuccessorWithWaitingQueue"),
                            ("busy-draft", "NeverRefuseBusyDraft"), ("ordinary", "NeverCommitOrdinaryDraft"),
                            ("busy-report", "NeverRefuseBusyReport"), ("marker-refused", "NeverRefuseReportReceipt"),
                            ("report", "NeverCommitHistoryReport"))),
    _case("rewrite-admission-current", "prepare the edit, then commit its cut and replacement together", model="rewrite-admission"),
    _case("continuation-admission-current", "continuations commit input, goal receipt or schedule binding together",
          model="continuation-admission"),
    _case("continuation-admission-split-input", "observed: a message write failure leaves its turn running",
          ("SplitContinuation",), "FailedStartLeavesNoTurn", model="continuation-admission"),
    _case("continuation-admission-split-binding", "observed: a failed schedule run keeps the unadmitted turn binding",
          ("SplitContinuation",), "FailedScheduleRetainsReceipt", model="continuation-admission"),
    _case("continuation-admission-restore-incomplete", "a partial running row is eligible for startup recovery",
          ("SplitContinuation",), "RestoreRequiresCommittedInput", model="continuation-admission"),
    _case("continuation-admission-goal-receipt", "observed: a failed manual start still records goal_resumed",
          ("EagerGoalReceipt",), "GoalReceiptRequiresAdmission", model="continuation-admission"),
    *(_case("continuation-admission-reach-" + name, "continuation admission reachability", witness=witness,
            model="continuation-admission")
      for name, witness in (("restore", "NeverRestoreAccepted"), ("failed-schedule", "NeverRefuseSchedule"),
                            ("failed-goal", "NeverRefuseManualGoal"), ("auto-budget", "NeverCommitAutoGoalBudget"))),
    _case("rewrite-admission-provider", "an unavailable provider is discovered after the cut",
          ("CutBeforePreparation",), "CutHasReplacement", model="rewrite-admission"),
    _case("rewrite-admission-write", "the replacement input write fails after the cut",
          ("CommitWithoutReplacement",), "CutHasReplacement", model="rewrite-admission"),
    _case("rewrite-admission-command", "editing an earlier message updates the active task goal",
          ("DispatchEditCommand",), "EditDoesNotDispatchCommand", model="rewrite-admission"),
    _case("rewrite-admission-history-read", "a committed replacement never appears when loading its model history fails",
          ("PublishAfterHistoryRead",), "AcceptedFailureShowsInput", model="rewrite-admission"),
    _case("rewrite-admission-stale-mode", "the replacement was prepared under a different planning mode",
          ("ReplaceDespiteModeChange",), "ReplacementMatchesMode", model="rewrite-admission"),
    _case("rewrite-admission-reach-mode-refusal", "a mode change leaves the original message in place",
          witness="NeverRejectChangedMode", model="rewrite-admission"),
    *(_case("rewrite-admission-reach-" + name, "replacement reachability", witness=witness, model="rewrite-admission")
      for name, witness in (("retry", "NeverRetryAndCommit"), ("restart", "NeverRestartWithReplacement"),
                            ("refusal", "NeverRestartAfterRefusal"), ("visible-failure", "NeverFailWithVisibleInput"))),
    _case("ask-answer-current", "HTTP and phone answers bind one human response to the visible turn and call", model="ask-answer"),
    *(_case("ask-answer-" + name, source, (switch,), invariant, model="ask-answer")
      for name, source, switch, invariant in (
        ("repeat", "a second answer is admitted before or after the waiter receives the first", "AllowSecondAnswer", "OneAcceptedAnswer"),
        ("stashed-handoff", "duplicate input overwrites the prepared first-answer receipt", "AllowSecondAnswer", "FirstAnswerSurvivesHandoff"),
        ("stale-turn", "a delayed answer with a reused tool call ID lands on a successor turn", "IgnoreCapturedTurn", "AnswerOwnsTurn"),
        ("stale-ack", "an old HTTP acknowledgement clears a newer or different conversation pause", "AckClearsVisiblePause", "VisiblePauseFollowsTurnEvents"),
        ("failed-readiness", "an answer is accepted after the question's readiness write failed", "AdmitAfterFailedReadiness", "FailedReadinessRefusesAnswer"),
    )),
    *(_case("ask-answer-reach-" + name, "answer and viewport reachability", witness=witness, model="ask-answer")
      for name, witness in (
        ("stash", "NeverAcceptedBeforeWaiter"), ("consumed", "NeverAwaitingAfterConsumption"),
        ("handoff", "NeverFirstAnswerRestarted"), ("successor", "NeverSameCallSuccessor"),
        ("new-ask", "NeverAckAfterNewAsk"), ("switch", "NeverAckAfterSwitch"),
        ("failed-readiness", "NeverPendingRequestAfterFailedReadiness"),
    )),
    _case("distillation-progress-current", "accepted batches cover the whole frozen history",
          model="distillation-progress"),
    *(_case("distillation-progress-" + guard, "seeded: " + guard, (guard,), invariant,
            model="distillation-progress")
      for guard, invariant in (("FinishAfterFirstBatch", "CompleteCoversScope"),
                               ("AdvanceBeforeAcceptance", "AcceptBeforeAdvance"),
                               ("ForgetCursorOnResume", "KeepCheckpoint"),
                               ("CountIncompleteRecord", "AcceptBeforeAdvance"),
                               ("ForgetSegmentOnResume", "KeepCheckpoint"))),
    _case("distillation-progress-resumed", "interrupt inside a record, resume and complete",
          witness="NeverCompleteAfterResume", model="distillation-progress"),
    _case("distillation-current", "exclusive manual review and scoped publication receipts",
          model="project-distillation"),
    *(_case("distillation-fault-" + guard, "seeded: " + guard, (guard,), invariant,
            model="project-distillation")
      for guard, invariant in (("AllowConcurrent", "OneManualRun"),
                               ("AllowForeignSource", "ScopedWrites"),
                               ("ReceiptWithoutWrite", "RealReceipts"))),
    _case("distillation-reach-all-targets", "one completed run saved both targets",
          witness="NeverBothTargets", model="project-distillation"),
    _case("graph-store-current", "additive merge, version-checked overwrite, receipt replay and owner deletion",
          model="graph-store"),
    *(_case("graph-store-fault-" + name, source, (switch,), invariant, model="graph-store")
      for name, source, switch, invariant in (
          ("lost-update", "seeded: overwrite a subject changed by another worker after it was read",
           "SkipVersionCheck", "NoLostUpdate"),
          ("replay-changed-body", "seeded: a repeated call id with a different body returns the old receipt as success",
           "ReplayChangedBody", "ReplayNeedsSameBody"),
          ("silent-merge", "seeded: one write reaching two subjects merges them without the model deciding",
           "MergeTwoSubjects", "RefusesTwoSubjects"),
          ("confirm-without-evidence", "seeded: a subject becomes confirmed with no evidence",
           "ConfirmWithoutEvidence", "ConfirmedHasEvidence"),
          ("rewrite-identity", "seeded: an identity key value is replaced by another",
           "RewriteIdentity", "IdentityKeyStable"),
          ("late-write", "seeded: a write lands after its owner was deleted",
           "WriteAfterDelete", "NoWriteAfterDelete"),
          ("additive-overwrite", "seeded: an additive write replaces the attributes another worker recorded",
           "AdditiveOverwrites", "AdditiveKeepsAttributes"))),
    *(_case("graph-store-reach-" + name, "graph store behavior reachability", witness=witness,
            model="graph-store")
      for name, witness in (
          ("confirmed", "NeverConfirmedWithEvidence"),
          ("replay", "NeverReplayedIdentical"),
          ("stale-refusal", "NeverRefusedStale"),
          ("merge-refusal", "NeverRefusedTwoSubjects"),
          ("owner-deleted", "NeverOwnerDeleted"))),
    _case("graph-picture-current", "draw eligible subjects and their stored relationships",
          model="graph-picture"),
    _case("graph-picture-phrase-neighbor", "seeded: hiding a phrase also drops the real subject whose only link ends there",
          ("DropPhraseNeighbor",), "RealSubjectsVisible", model="graph-picture"),
    _case("graph-picture-draw-phrase", "seeded: a phrase is painted as its own node",
          ("DrawPhrase",), "PhraseHidden", model="graph-picture"),
    _case("graph-picture-add-scope", "seeded: a synthetic scope node joins disconnected groups",
          ("AddScope",), "NoSyntheticScope", model="graph-picture"),
    _case("graph-picture-invent-fact", "seeded: a line becomes a factual relationship without a stored link",
          ("InventFact",), "FactsAreStored", model="graph-picture"),
    *(_case("graph-picture-reach-" + name, "graph picture reachability", witness=witness,
            model="graph-picture")
      for name, witness in (
          ("sole", "NeverDrawsSole"),
          ("phrase-neighbor", "NeverDrawsPhraseNeighbor"),
          ("phrase-bridge", "NeverShowsSeparatePhraseNeighbors"),
          ("capped-bridge", "NeverShowsSeparatePagedSubjects"),
          ("separate-pairs", "NeverShowsSeparatePairs"))),
    _case("graph-record-current", "ordinary turns publish independently of graph coverage", model="graph-record"),
    _case("graph-record-fault-write-owner", "seeded: a graph write bypasses its eligible owner",
          ("BypassOwner",), "AuthorizedWrite", model="graph-record"),
    _case("graph-record-fault-write-evidence", "seeded: a write trusts absent or foreign evidence",
          ("TrustClaimedEvidence",), "ScopedEvidence", model="graph-record"),
    _case("graph-record-reach-write", "a manager elects to record verified results",
          witness="NeverVoluntaryWrite", model="graph-record"),
    _case("graph-record-fault-hold", "seeded: unrecorded results withhold an admissible answer",
          ("HoldForGraph",), "AdmittedAnswerPublishes", model="graph-record"),
    _case("graph-record-reach-unrecorded", "results remain available for on-demand extraction",
          witness="NeverPublishedWithUnrecorded", model="graph-record"),
    _case("graph-local-projection-current", "automatic local records use only new completed rounds",
          model="graph-local-projection"),
    *(_case("graph-local-projection-fault-" + name, source, (switch,), invariant, model="graph-local-projection")
      for name, source, switch, invariant in (
          ("legacy", "seeded: projecting an old turn", "ScanLegacy", "NewTurnsOnly"),
          ("unpaired", "seeded: accepting an ambiguous result", "TrustUnpairedResult", "PairedResultsOnly"),
          ("clear", "seeded: a late write resurrects cleared records", "IgnoreClear", "ClearCancelsPending"),
          ("duplicate", "seeded: restarting applies a receipt twice", "ReplayTwice", "ReceiptCommitsOnce"),
          ("answer", "seeded: projection holds a completed answer", "HoldAnswer", "AnswerPublishes"),
      )),
    _case("graph-local-projection-reach-restored", "an eligible round projects after replacement",
          witness="NeverRestoredRecording", model="graph-local-projection"),
    _case("graph-revision-current", "commits and clears advance, refusals and previews do not, and the client keeps a newer picture",
          model="graph-revision"),
    *(_case("graph-revision-fault-" + name, source, (switch,), invariant, model="graph-revision")
      for name, source, switch, invariant in (
          ("refuse-advances", "seeded: a refused batch advances the revision",
           "RefuseAdvances", "RefusedDoesNotAdvance"),
          ("clear-stays", "seeded: clearing reuses the revision it deleted",
           "ClearStays", "ClearAdvances"),
          ("apply-older", "seeded: a stale read replaces a newer picture",
           "ApplyOlder", "ClientKeepsNewer"),
          ("preview-bumps", "seeded: an uncommitted preview spends a committed revision",
           "PreviewBumpsRevision", "PreviewIsNotRevision"))),
    *(_case("graph-revision-reach-" + name, "graph revision reachability", witness=witness,
            model="graph-revision")
      for name, witness in (
          ("commit", "NeverShownCommit"),
          ("clear", "NeverShownClear"),
          ("refuse", "NeverRefused"))),
    _case("graph-delivery-current", "owner and revision identify a snapshot on an open conversation stream",
          model="graph-delivery"),
    *(_case("graph-delivery-fault-" + name, source, (switch,), invariant, model="graph-delivery")
      for name, source, switch, invariant in (
          ("revision-only", "seeded: moving between owners with the same revision sends no frame",
           "CompareRevisionOnly", "PollAnnouncesOwner"),
          ("old-picture", "seeded: an owner change leaves the previous graph visible during the read",
           "KeepOldOwnerPicture", "PictureBelongsToAnnouncedOwner"),
          ("late-read", "seeded: a read from the old owner completes after the owner changes",
           "ApplyObsoleteRead", "PictureBelongsToAnnouncedOwner"))),
    *(_case("graph-delivery-reach-" + name, "graph owner delivery reachability", witness=witness,
            model="graph-delivery")
      for name, witness in (
          ("equal-revision", "NeverShowsEqualMove"),
          ("lower-revision", "NeverShowsLowerMove"),
          ("discard-old-read", "NeverDiscardsOldRead"))),
    _case("graph-replay-current", "a manual extraction's source rounds have independent graph receipts",
          model="graph-replay"),
    _case("graph-replay-fault-local-calls-model", "seeded: a local extraction invokes a model",
          ("LocalCallsModel",), "OnlySemanticCallsModel", model="graph-replay"),
    _case("graph-replay-reach-semantic-model", "explicit enrichment can invoke its model",
          witness="NeverCallsModel", model="graph-replay"),
    _case("graph-replay-fault-ignore-source", "seeded: two independent model runs reuse a raw call id",
          ("IgnoreSourceRound",), "NewSourceGetsItsOwnReceipt", model="graph-replay"),
    _case("graph-replay-fault-changed-body", "seeded: a retry with changed arguments uses the saved receipt",
          ("AcceptChangedBody",), "RetryUsesOriginalBody", model="graph-replay"),
    _case("graph-replay-fault-answers-ask", "seeded: requesting extraction consumes a pending human ask",
          ("ExtractAnswersAsk",), "BusyAskSurvives", model="graph-replay"),
    _case("graph-replay-fault-clear-before-admission", "seeded: replacing a busy conversation's graph clears it",
          ("ClearBeforeAdmission",), "BusyGraphSurvives", model="graph-replay"),
    _case("graph-replay-fault-clear-in-planning", "seeded: replacing a planning conversation's graph clears it",
          ("ClearInPlanning",), "PlanningGraphSurvives", model="graph-replay"),
    _case("graph-replay-fault-clear-other-owner", "seeded: a stale confirmation clears the new project after a move",
          ("IgnoreConfirmedOwner",), "ClearHonorsConfirmedOwner", model="graph-replay"),
    *(_case("graph-replay-basic-fault-" + name, source, (switch,), invariant, model="graph-replay")
      for name, source, switch, invariant in (
          ("delay-subjects", "seeded: publishing subjects waits for relationship completion",
           "DelayBasicSubjects", "BasicSubjectsAreVisible"),
          ("shared-stage-receipt", "seeded: the relationship phase treats the subject checkpoint as its own receipt",
           "ShareBasicStageReceipt", "BasicRelationCompletionHasReceipt"),
          ("relations-before-subjects", "seeded: a relationship receipt commits before its source's subjects",
           "BasicRelationsBeforeSubjects", "BasicRelationsFollowSubjects"),
          ("shared-advanced-receipt", "seeded: advanced enrichment treats a basic receipt as its own",
           "ShareBasicWithAdvanced", "NewSourceGetsItsOwnReceipt"))),
    *(_case("graph-replay-basic-reach-" + name, source, witness=witness, model="graph-replay")
      for name, source, witness in (
          ("subjects-visible", "accepted subjects are visible while the relationship phase is pending",
           "NeverPublishesBasicSubjectsFirst"),
          ("empty", "an empty subject result can complete with an empty relationship receipt",
           "NeverCompletesEmptyBasicSource"),
          ("failure-resume", "a failed relationship phase resumes with its already published subjects",
           "NeverResumesFailedBasicSource"),
          ("advanced-after-basic", "advanced enrichment can record the same source after basic enrichment",
           "NeverCompletesBasicThenAdvanced"))),
    *(_case("graph-replay-reach-" + name, "extraction receipt reachability", witness=witness,
            model="graph-replay")
      for name, witness in (
          ("independent-sources", "NeverBothSourcesCommit"),
          ("same-body", "NeverReplays"),
          ("changed-body", "NeverRefusesChangedBody"),
          ("busy-refused", "NeverRefusesBusy"),
          ("planning-refused", "NeverRefusesPlanning"),
          ("owner-refused", "NeverRefusesStaleOwner"),
          ("clear-admitted", "NeverClearsAfterAdmission"))),
    _case("task-panel-cleanup-owner", "seeded: old producer cleanup changes successor metadata", ("CleanupOtherOwner",), "CleanupKeepsOwner", model="task-panel"),
    _case("task-panel-orphan", "seeded: startup leaves interrupted producer running", ("SkipRecovery",), "NoOrphanAfterRestore", model="task-panel"),
    _case("task-panel-connection-budget", "observed two-window draft PUT starvation when separate panel SSE occupies all six H1 slots", ("SeparatePanelConnection",), "SaveConnectionAvailable", model="task-panel"),
    _case("visible-history-current", "scanned tail and older cursors, detail expansion and rewind", model="visible-history"),
    _case("visible-history-visible-cursor", "seeded: SSE starts from the last rendered row",
          ("UseVisibleCursor",), "NoDeferredReplay", model="visible-history"),
    _case("visible-history-skipped-older", "seeded: the older cursor skips the previous visible message",
          ("SkipOlderMessage",), "PreviousMessageReached", model="visible-history"),
    _case("visible-history-stale-work", "seeded: rewind keeps a deleted range",
          ("KeepRewoundWork",), "WorkStillStored", model="visible-history"),
    _case("visible-history-reach-live", "witness", witness="NeverOpenAndCatchUp", model="visible-history"),
    _case("visible-history-reach-rewind", "witness", witness="NeverPageExpandRewind", model="visible-history"),
    _stream("stream-panel-cursor", "seeded: panel cursor emitted as chat SSE id", ("PanelCursorAsChatID",), "PanelCursorIsIndependent"),
    _stream("stream-work-revision", "seeded: work revision emitted as chat SSE id", ("WorkRevisionAsChatID",), "PanelCursorIsIndependent"),
    _stream("stream-panel-reach", "named panel frame reaches shared SSE without a chat cursor", witness="NeverPanelFrame"),
    _case("task-panel-current", "atomic owned publication and idempotent delivery", model="task-panel"),
    _case("task-panel-late-owner", "seeded: deleted or stopped producer publishes", ("IgnoreOwner",), "OwnerRequired", model="task-panel"),
    _case("task-panel-before-commit", "seeded: publish before durable commit", ("DeliverBeforeCommit",), "CommittedBeforeDelivery", model="task-panel"),
    _case("task-panel-duplicate", "seeded: duplicate operation consumes another revision", ("ApplyDuplicate",), "Idempotent", model="task-panel"),
    _case("task-panel-stale-base", "seeded: first writer commits its captured base after another writer", ("IgnoreBaseRevision",), "BaseRevisionRequired", model="task-panel"),
    _case("task-panel-changed-body", "seeded: an operation identity is reused with a changed body", ("IgnoreOperationDigest",), "OperationBodyStable", model="task-panel"),
    *(_case("task-panel-reach-" + name, "publication and lifecycle reachability", witness=witness, model="task-panel")
      for name, witness in (("publication", "NeverPublished"), ("competing-writer", "NeverCompetingWriter"),
                            ("restore", "NeverRestored"), ("two-windows", "NeverTwoWindows"))),
    _case("panel-instance-current", "committed observations and source lifecycle control visibility", model="panel-instance"),
    _case("panel-instance-opening", "observed: the initial snapshot appears as data", ("ShowInitial",), "VisibilityRequiresEvidence", model="panel-instance"),
    _case("panel-instance-closed", "seeded: a closed instance remains eligible after publication", ("IgnoreClose",), "ClosedStaysHidden", model="panel-instance"),
    _case("panel-instance-task", "seeded: closing a source stops the task", ("StopTurnOnClose",), "TaskUnaffected", model="panel-instance"),
    *(_case("panel-instance-reach-" + name, "instance lifecycle reachability", witness=witness, model="panel-instance")
      for name, witness in (("running", "NeverRunningEmpty"), ("zero", "NeverRetainedZero"),
                            ("close", "NeverClosedRunning"), ("empty-finish", "NeverSettledEmpty"))),
    _case("panel-close-ordering-current", "durable close, exact cancellation, independent source exit", model="panel-close-ordering"),
    *(_case("panel-close-ordering-" + name, "guard mutation at the host close boundary", (switch,), invariant,
            model="panel-close-ordering")
      for name, switch, invariant in (
          ("rollback", "CancelBeforeCommit", "FailedCloseDoesNotCancel"),
          ("ack", "AckBeforeCancel", "AckAfterCancellation"),
          ("sibling", "CancelSibling", "CloseCancelsOnlyOwner"),
          ("publication", "AcceptLateWrite", "NoLatePublication"),
          ("journal", "CloseWithoutDeletion", "CloseRecordsDeletion"),
          ("restart", "ForgetCloseOnRestart", "CloseSurvivesRestart"),
          ("scope", "AcceptForeignClose", "ForeignDoesNotClose"),
      )),
    *(_case("panel-close-ordering-reach-" + name, "host ordering reachability", witness=witness,
            model="panel-close-ordering")
      for name, witness in (
          ("retry", "NeverRetryAfterWriteFailure"), ("unwinding", "NeverAckBeforeJoin"),
          ("crash", "NeverCrashBeforeCancel"), ("publish-first", "NeverPublishBeforeClose"),
          ("close-first", "NeverRejectCapturedPublish"),
      )),
    _case("panel-close-delivery-current", "close acknowledgement fences delayed projection replies", model="panel-close-delivery"),
    *(_case("panel-close-delivery-" + name, "guard mutation at the client close boundary", (switch,), invariant,
            model="panel-close-delivery")
      for name, switch, invariant in (
          ("ack", "IgnoreCloseAck", "AckHidesCurrentInstance"),
          ("stale-payload", "ApplyOldPayload", "OldPayloadCannotRevive"),
          ("stale-ack", "ApplyOldAck", "OldAckCannotAffectCurrentVisit"),
      )),
    *(_case("panel-close-delivery-reach-" + name, "client delivery reachability", witness=witness,
            model="panel-close-delivery")
      for name, witness in (("ack-crossing", "NeverCrossedAck"), ("old-visit", "NeverReturnedOldAck"),
                            ("reconnect", "NeverReconnectedClosed"))),
    _case("panel-ownership-current", "owned running source and per-conversation recovery isolation", model="panel-ownership"),
    _case("panel-ownership-steal", "observed: another publisher erased the live source owner and running marker", ("StealRunningSource",), "RunningOwnerKept", model="panel-ownership"),
    _case("panel-ownership-recovery", "observed: one malformed optional panel aborted recovery of unrelated conversations", ("AbortAllRecovery",), "HealthyThreadsRecover", model="panel-ownership"),
    *(_case("panel-ownership-reach-" + name, "owned source and independent recovery reachability", witness=witness, model="panel-ownership")
      for name, witness in (("running", "NeverRunningSource"), ("refusal", "NeverRejectedOtherPublisher"),
                            ("recovery", "NeverHealthyRecovery"))),
    _case("panel-frame-current", "separate sent/applied/acknowledged revisions and retain hidden resynchronization", model="panel-frame"),
    *(_case("panel-frame-" + name, source, (switch,), invariant, model="panel-frame")
      for name, source, switch, invariant in (
          ("hidden-resync", "observed: a hidden rejected callback lost its only snapshot retry", "ForgetHiddenResync", "RecoveryRemainsSendable"),
          ("early-ack", "seeded: acknowledge a revision before the plugin applies it", "AckBeforeApply", "AcknowledgedWasApplied"),
          ("incompatible", "seeded: execute an incompatible pinned definition", "ExecuteIncompatible", "OnlyCompatibleExecutes"),
          ("silent-timeout", "seeded: a callback timeout has no visible failure", "SilentTimeout", "FailureIsVisible"))),
    *(_case("panel-frame-reach-" + name, "iframe delivery reachability", witness=witness, model="panel-frame")
      for name, witness in (("hidden-failure", "NeverHiddenFailure"), ("hidden-recovery", "NeverHiddenRecovery"),
                            ("inflight", "NeverAdvanceInflight"), ("timeout", "NeverTimeout"))),
    _case("panel-projection-current", "per-panel revision/tombstone merge of atomic snapshots across live updates", model="panel-projection"),
    *(_case("panel-projection-" + name, source, (switch,), invariant, model="panel-projection")
      for name, source, switch, invariant in (
          ("stale-cursor", "observed: Q advancing caused P's only definition snapshot to be discarded", "RejectStaleCursor", "EligibleSnapshotAdmitted"),
          ("delete", "seeded: an older GET resurrects a newer deletion", "ForgetDelete", "DeletedNeverResurrects"),
          ("overwrite", "seeded: an older GET overwrites a newer applied revision", "OverwriteNewer", "NewerRevisionRetained"),
          ("visit", "seeded: a previous conversation visit changes the selected projection", "IgnoreVisit", "PreviousVisitIgnored"),
          ("omitted", "observed: authoritative reconnect absence left a missing observation causing endless GETs", "KeepCoveredObservation", "CoveredAbsenceSettles"))),
    *(_case("panel-projection-reach-" + name, "snapshot/live stream crossing reachability", witness=witness, model="panel-projection")
      for name, witness in (("known-update", "NeverCrossedKnownUpdate"), ("new-panel", "NeverNewPanelMerged"),
                            ("delete", "NeverDeleteDuringGet"), ("visit", "NeverVisitDuringGet"),
                            ("omitted", "NeverReconnectAbsence"))),
    _case("panel-producer-current", "owned collector/workers join after reducing terminal HTTP observations", model="panel-producer"),
    _case("panel-producer-stop", "observed: Stop discarded a real HTTP response before reducer delivery", ("DropObservedResult",), "ObservedResultsRetained", model="panel-producer"),
    _case("panel-producer-stop-return", "observed cancellation branch cannot lose a response from the final reducer", ("DropObservedResult",), "ReturnedObservationsApplied", model="panel-producer"),
    _case("panel-producer-early-return", "seeded: source returns before joining owned workers", ("FinishBeforeJoin",), "ReturnWaitsForJoin", model="panel-producer"),
    _case("panel-producer-unapplied-return", "seeded: early return omits queued terminal observations", ("FinishBeforeJoin",), "ReturnedObservationsApplied", model="panel-producer"),
    _case("panel-producer-origin-identity", "observed: omitted versus explicit default origin ports generated two checks for one asset", ("NonCanonicalIdentity",), "RequestsAtMostOnce", model="panel-producer"),
    _case("panel-producer-reach-complete", "real observation and duplicate row reach the joined reducer", witness="NeverCompletedWitness", model="panel-producer"),
    _case("panel-producer-reach-stop", "observed response survives cancellation before receipt delivery", witness="NeverCancelledObservationWitness", model="panel-producer"),
    _case("mobile-panel-current", "immutable bounded transfers, current visit ownership and independent chat replay", model="mobile-panel"),
    *(_case("mobile-panel-" + name, source, (switch,), invariant, model="mobile-panel")
      for name, source, switch, invariant in (
          ("mixed-revision", "seeded: a later manifest revision replaces bytes during a transfer", "MixTransferRevision", "FrozenTransferRevision"),
          ("late-visit", "refinement of observed late-visit class: A to B to A accepts the first A's old reply", "AcceptLateVisit", "CurrentVisitOwnsApply"),
          ("partial", "seeded: render after one of two chunks", "ApplyPartialBody", "CompleteBodyBeforeApply"),
          ("unvalidated", "seeded: a partial body bypasses whole-body validation", "ApplyPartialBody", "ValidatedBodyBeforeApply"),
          ("old-close", "seeded: a stale transfer cancellation deletes its successor", "CloseOtherTransfer", "OldCloseKeepsSuccessor"),
          ("chat-seq", "seeded: panel delivery overwrites the conversation replay cursor", "UsePanelCursorForChat", "PanelCursorKeepsChatSeq"),
          ("refresh", "seeded: newer manifest cancels an unfinished read", "RefreshCancelsTransfer", "ManifestKeepsActiveTransfer"))),
    *(_case("mobile-panel-reach-" + name, "mobile snapshot, patch and visit recovery reachability", witness=witness, model="mobile-panel")
      for name, witness in (("snapshot", "NeverSnapshotApplied"), ("patch", "NeverPatchApplied"),
                            ("visit", "NeverVisitRecovered"), ("refresh", "NeverRefreshCompleted"))),
    _case("inspector-registry-current", "owned registered tabs, mounted iframe, and fresh automatic intent",
          model="inspector-registry"),
    *(_case("inspector-registry-" + name, source, (switch,), invariant, model="inspector-registry")
      for name, source, switch, invariant in (
          ("sidebar", "seeded: a standalone conversation borrows the sidebar project", "BorrowSidebarProject", "ProjectScopeCorrect"),
          ("thread", "seeded: a task tab binds to another conversation's projection", "IgnoreThreadScope", "ThreadScopeCorrect"),
          ("foreign-row", "seeded: an eligible tab renders another conversation's row along with its own", "ExposeForeignTaskRows", "EveryMountedRowIsOwned"),
          ("history", "seeded: switching off the project mode hides the recorded project", "ForgetHistory", "HistoryRemainsVisible"),
          ("fallback", "observed: a selected task tab disappeared without selecting Agents", "BlankFallback", "FallbackSelectsAvailable"),
          ("frame", "seeded: switching to Collaboration destroys the mounted task frame", "UnmountHiddenFrame", "HiddenFrameRetained"),
          ("project-status", "observed: a new project briefly committed the previous project's error and connection status", "ExposeForeignProjectStatus", "ProjectStatusOwned"),
          ("signal-owner", "seeded: a captured signal focuses its tab after conversation selection changed", "IgnoreSignalOwner", "AutoOpenOwnerMatches"),
          ("signal-replaced", "seeded: an older captured signal focuses a tab after another instance was discovered", "IgnoreSupersededSignal", "AutoOpenUsesLatestSignal"),
          ("signal-deleted", "seeded: the only signaled instance was removed before the callback", "AcceptDeletedSignal", "AutoOpenRequiresPresentInstance"),
          ("signal-replayed", "seeded: restoring a known instance focuses the task tab again", "ReplayStealsFocus", "ReplayDoesNotOpen"),
          ("work-focus", "seeded: work registration steals inspector focus", "WorkStealsFocus", "WorkAvailabilityKeepsFocus"))),
    *(_case("inspector-registry-reach-" + name, "registered render and focus reachability",
            witness="Never" + witness, model="inspector-registry")
      for name, witness in (("both", "BothAvailable"), ("history", "HistorySelected"), ("fallback", "SafeFallback"),
                            ("retained", "HiddenIframe"), ("filtered", "FilteredForeignRow"),
                            ("standalone-work", "StandaloneWork"),
                            ("open", "AutoOpened"), ("stale-owner", "RefusedStaleOwner"),
                            ("superseded", "RefusedSuperseded"), ("deleted", "RefusedDeleted"), ("replay", "Replayed"))),
    _case("speech-capture-current", "auto MP4 normalizes after the final chunk; cancellation and limits remain active",
          model="speech-capture"),
    *(_case(name, source, (switch,), invariant, model="speech-capture")
      for name, source, switch, invariant in (
        ("speech-capture-known-mp4", "observed 2026-11-17 iPhone MP4 rejected by ASR; real capture regression fails without normalization",
         "AutoMP4Unchanged", "ASRCompatible"),
        ("speech-capture-missing-tail", "seeded: snapshot before the final dataavailable event",
         "SnapshotBeforeTail", "FinalChunkRetained"),
        ("speech-capture-oversize-wav", "seeded: converted WAV bypasses the input byte limit",
         "SkipConvertedLimit", "ConvertedBytesBounded"),
        ("speech-capture-late-cancelled", "seeded: publish a conversion after its owner was cancelled",
         "IgnoreCancelledConversion", "CancelledNeverPublished"),
    )),
    *(_case(name, "witness", witness=witness, model="speech-capture") for name, witness in (
        ("speech-capture-reach-wav", "NeverWAVReady"),
        ("speech-capture-reach-native", "NeverNativeReady"),
        ("speech-capture-reach-size-refusal", "NeverConvertedLimitRefusal"),
        ("speech-capture-reach-cancel-conversion", "NeverCancelledConversion"),
        ("speech-capture-reach-decode-failure", "NeverDecodeFailure"),
    )),
    _case("speech-playback-current", "all segments and samples drain across unrelated paired-phone catalog refreshes",
          model="speech-playback"),
    *(_case(name, source, (switch,), invariant, model="speech-playback")
      for name, source, switch, invariant in (
        ("speech-playback-known-refresh", "observed 2026-11-17 provider revision cancels paired playback; real HTTP/player regression reproduces it",
         "RefreshCancelsPaired", "PairedRefreshKeepsOwner"),
        ("speech-playback-skip-drain", "seeded: advance the segment loop before queued sources end",
         "AdvanceBeforeDrain", "NextPartWaitsForDrain"),
        ("speech-playback-drop-tail", "seeded: normal completion before the last text segment",
         "DropLastSegment", "SuccessIncludesAllAudio"),
        ("speech-playback-ignore-revocation", "seeded: preserve queued audio after actual authority loss",
         "IgnoreAuthorityLoss", "AuthorityLossStopsAudio"),
    )),
    *(_case(name, "witness", witness=witness, model="speech-playback") for name, witness in (
        ("speech-playback-reach-complete", "NeverCompleteAfterRefresh"),
        ("speech-playback-reach-queued-refresh", "NeverRefreshWithQueuedAudio"),
        ("speech-playback-reach-between-refresh", "NeverRefreshBetweenParts"),
        ("speech-playback-reach-pending-refresh", "NeverRefreshWhileWaiting"),
        ("speech-playback-reach-local-refresh-cancel", "NeverStandaloneCatalogCancel"),
        ("speech-playback-reach-cancel-queued", "NeverCancelQueuedAudio"),
    )),
    _case("direct-responses-history-current", "follow-up uses input types and preserves the transcript",
          model="direct-responses-history"),
    _case("direct-responses-history-output-text", "historical v0.1.91: the second request replays output_text as input",
          ("ReplayOutputText",), "RequestsUseInputTypes", model="direct-responses-history"),
    _case("direct-responses-history-dropped-reply", "seeded: avoid rejection by dropping the assistant's reply",
          ("DropAssistantHistory",), "HistoryPreserved", model="direct-responses-history"),
    _case("direct-responses-history-reach-text", "plain assistant history reaches the second request",
          witness="NeverTextFollowUp", model="direct-responses-history"),
    _case("direct-responses-history-reach-rich", "rich assistant history reaches the second request",
          witness="NeverRichFollowUp", model="direct-responses-history"),
    _case("pairlink-lan-current", "one authorized data path and no replay of an unknown write",
          model="pairlink-lan"),
    _case("pairlink-lan-late-attach", "a pending TLS attachment arrives after fallback",
          ("AcceptLateAttach",), "FallbackFencesLateLAN", model="pairlink-lan"),
    _case("pairlink-lan-dual-admission", "relay task traffic is admitted during direct use",
          ("AcceptRelayOnLAN",), "OnlyCurrentPathDispatches", model="pairlink-lan"),
    _case("pairlink-lan-expired-authority", "the LAN accepted a task after the gateway lease expired",
          ("IgnoreExpiredAuthority",), "ExpiredCannotDispatch", model="pairlink-lan"),
    _case("pairlink-lan-unknown-write-replay", "fallback repeats an unacknowledged mutation",
          ("ReplayUnknownWrite",), "WriteIsNotReplayed", model="pairlink-lan"),
    _case("pairlink-lan-reach-direct", "admission reaches an authenticated direct connection",
          witness="NeverLiveLAN", model="pairlink-lan"),
    _case("pairlink-lan-reach-fallback-after-write", "a write without a receipt reaches relay recovery",
          witness="NeverFallbackAfterWrite", model="pairlink-lan"),
    _case("responses-transport-current", "heartbeat and body progress preserve a healthy Responses stream",
          model="responses-transport"),
    _case("responses-transport-stale-idle", "observed: a queued timeout closes a body after its deadline moved",
          ("CloseOnStaleCallback",), "SilenceRequired", model="responses-transport"),
    _case("responses-transport-empty-heartbeat", "observed: an empty data heartbeat is decoded as JSON",
          ("DecodeEmptyHeartbeat",), "HeartbeatIsNotJSON", model="responses-transport"),
    _case("responses-transport-leaked-event-name", "observed: a name-only frame suppresses the next completion",
          ("RetainEmptyFrameName",), "FrameNameIsScoped", model="responses-transport"),
    *(_case("responses-transport-reach-" + name, "witness", witness=witness, model="responses-transport")
      for name, witness in (
        ("idle", "NeverBecameIdle"),
        ("late-callback", "NeverCompletedAfterStale"),
        ("empty-heartbeat", "NeverCompletedAfterEmpty"),
        ("named-heartbeat", "NeverCompletedAfterNamed"),
        ("stop", "NeverCancelled"),
    )),
    _case("dial-recovery-current", "one bounded reconnect on certain pre-dispatch dial timeout", model="dial-recovery"),
    _case("dial-recovery-aliases-caller-deadline", "observed: the live dialer's deadline alias suppresses recovery",
          ("LoseLiveDialTimeout",), "LiveFirstDialCanRecover", model="dial-recovery"),
    _case("dial-recovery-ambiguous-replay", "seeded: reconnecting after a managed POST may repeat accepted work",
          ("RetryAfterConnection",), "NoReplayAfterDispatch", model="dial-recovery"),
    _case("dial-recovery-reconnect-after-stop", "seeded: Stop does not withdraw the pending replacement dial",
          ("RetryAfterStop",), "NoReconnectAfterStop", model="dial-recovery"),
    _case("dial-recovery-unbounded", "seeded: the replacement dial can itself start another replacement",
          ("RepeatRecovery",), "OneReconnect", model="dial-recovery"),
    *(_case("dial-recovery-reach-" + name, "witness", witness=witness, model="dial-recovery")
      for name, witness in (
          ("success", "NeverRecoverBeforeDispatch"),
          ("exhausted", "NeverExhaustDialBudget"),
          ("stop", "NeverStopPendingReconnect"),
          ("header-loss", "NeverRefuseManagedHeaderReplay"),
          ("isolated", "NeverKeepIsolatedCallSingle"),
    )),
    _case("chat-heartbeats-current", "empty wire frames keep Chat transport alive without model progress",
          model="chat-heartbeats"),
    _case("chat-heartbeats-sdk-budget", "observed: the SDK counts legitimate comments toward its empty-message limit",
          ("SpendHeartbeatBudget",), "HeartbeatDoesNotFail", model="chat-heartbeats"),
    _case("chat-heartbeats-empty-data", "observed: the SDK tries to decode an empty data payload",
          ("DecodeEmptyHeartbeat",), "HeartbeatDoesNotFail", model="chat-heartbeats"),
    _case("chat-heartbeats-false-progress", "seeded: transport activity prematurely admits siblings",
          ("HeartbeatAsProgress",), "AdmissionNeedsModelContent", model="chat-heartbeats"),
    _case("chat-heartbeats-drop-error-boundary", "observed: removing the separator of a valid error delays it until EOF",
          ("DropErrorBoundary",), "ErrorFrameSettlesWithoutClose", model="chat-heartbeats"),
    *(_case("chat-heartbeats-reach-" + name, "witness", witness=witness, model="chat-heartbeats")
      for name, witness in (
        ("many-comments", "NeverCompletedAfterComments"),
        ("empty-data", "NeverCompletedAfterEmptyData"),
        ("idle", "NeverIdleAfterHeartbeat"),
        ("cancelled", "NeverCancelledAfterHeartbeat"),
        ("truncated", "NeverTruncatedAfterHeartbeat"),
        ("invalid", "NeverInvalidAfterHeartbeat"),
        ("held-error", "NeverServerErrorAfterHeartbeat"),
    )),
    _case("model-mode-current", "mode changes hold exclusive source admission", model="model-mode"),
    _case("model-mode-sampled", "seeded idle sample races a new source check",
          ("SampleThenCommit",), "SwitchIsIdle", model="model-mode"),
    _case("model-mode-reach", "witness", witness="NeverSwitchWithBoundRequest", model="model-mode"),
    _case("model-mode-drop-bound-catalog", "historical de0d69b: gateway refresh drops the running LOCAL source",
          ("DropBoundCatalog",), "BoundCatalogSurvives", model="model-mode"),
    _case("model-mode-rewrite-recovery", "historical de0d69b: recovery resolves the current preset instead of the durable binding",
          ("RewriteRecoveredModel",), "RecoveryKeepsBinding", model="model-mode"),
    _case("model-mode-reach-recovery", "witness", witness="NeverRecoverAfterSwitch", model="model-mode"),
    _case("model-mode-recover-before-discovery", "historical de0d69b: startup restores an account binding before its catalog arrives",
          ("RecoverBeforeDiscovery",), "RecoveryWaitsForDiscovery", model="model-mode"),
    _case("model-mode-ignore-revocation", "seeded: retained catalogs ignore actual source revocation",
          ("IgnoreRevocation",), "RevocationClosesSource", model="model-mode"),
    _case("mcp-call-recovery-current", "one renewed session for a verified MCP rejection",
          model="mcp-call-recovery"),
    _case("mcp-call-recovery-uncertain", "seeded: replays a call whose outcome is unknown",
          ("RetryUncertain",), "VerifiedBeforeRetry", model="mcp-call-recovery"),
    _case("mcp-call-recovery-ignores-block", "historical f83aeeb: starts more work after failure",
          ("IgnoreBlock",), "NoWorkAfterBlock", model="mcp-call-recovery"),
    _case("mcp-call-recovery-unlimited-renewal", "seeded: repeatedly renews an expired session",
          ("RenewAgain",), "OneReplacement", model="mcp-call-recovery"),
    _case("mcp-call-recovery-leaves-manager-running", "seeded: the active manager request survives the worker failure",
          ("LeaveManagerRunning",), "ManagerCancellationRequested", model="mcp-call-recovery"),
    _case("mcp-call-recovery-blocks-deadline", "historical 9b799b2: a per-call deadline blocks the task",
          ("BlockDeadline",), "DeadlineKeepsAdmission", model="mcp-call-recovery"),
    _case("mcp-call-recovery-continues-after-deadline", "witness", witness="NeverNextWorkAfterDeadline",
          model="mcp-call-recovery"),
    _case("mcp-call-recovery-blocks-missing-argument", "historical 9b799b2: missing input dispatches and blocks work",
          ("DispatchMissing", "BlockMissing"), "MissingKeepsAdmission", model="mcp-call-recovery"),
    _case("mcp-call-recovery-dispatches-missing-argument", "seeded: sends the invalid request before reporting it",
          ("DispatchMissing",), "MissingNeverDispatches", model="mcp-call-recovery"),
    _case("mcp-call-recovery-allows-remote-tool-error", "seeded: gives a remote error the same admission as a local rejection",
          ("AllowToolError",), "RemoteErrorBlocks", model="mcp-call-recovery"),
    _case("mcp-call-recovery-continues-after-missing-argument", "witness", witness="NeverAdmitsWorkAfterMissing",
          model="mcp-call-recovery"),
    _case("mcp-call-recovery-blocks-rate-limit", "historical 27b1543 (#179): a rate limit blocks the task",
          ("BlockRateLimit",), "RateLimitKeepsAdmission", model="mcp-call-recovery"),
    _case("mcp-call-recovery-continues-after-rate-limit", "witness", witness="NeverAdmitsWorkAfterRateLimit",
          model="mcp-call-recovery"),
    _case("mcp-call-recovery-blocks-wrong-type", "historical 27b1543 (#180): wrong input type dispatches and blocks work",
          ("DispatchWrongType", "BlockWrongType"), "WrongTypeKeepsAdmission", model="mcp-call-recovery"),
    _case("mcp-call-recovery-dispatches-wrong-type", "seeded: sends the wrong input type before reporting it",
          ("DispatchWrongType",), "WrongTypeNeverDispatches", model="mcp-call-recovery"),
    _case("mcp-call-recovery-continues-after-wrong-type", "witness", witness="NeverAdmitsWorkAfterWrongType",
          model="mcp-call-recovery"),
    _case("mcp-call-recovery-reach-success", "witness", witness="NeverRecovered", model="mcp-call-recovery"),
    _case("mcp-call-recovery-reach-block", "witness", witness="NeverBlocked", model="mcp-call-recovery"),
    _case("concurrency-cap-current", "one task's running sub-agents stay within the live cap",
          model="concurrency-cap"),
    _case("concurrency-cap-shrink-keeps-holders",
          "historical, shipped through v0.1.77: lowering the cap left workers that already held a slot running",
          ("ShrinkKeepsHolders",), "HoldersWithinCap", model="concurrency-cap"),
    _case("concurrency-cap-normalize-invalid-save",
          "historical d62315b: Settings acknowledged an invalid cap and applied the default",
          ("NormalizeInvalidSave",), "InvalidSaveRefused", model="concurrency-cap"),
    _case("concurrency-cap-reach-refusal", "witness", witness="NeverRefused", model="concurrency-cap"),
    _case("concurrency-cap-reach-preempt", "witness", witness="NeverPreempted", model="concurrency-cap"),
    _case("phone-roster-current", "a watchdog finish stays failed and the running count stays one row per worker",
          model="phone-roster"),
    _case("phone-roster-ignore-timeout",
          "seeded: a watchdog finish is stored as an error the phone does not retire",
          ("IgnoreTimeout",), "DeadStaysDead", model="phone-roster"),
    _case("phone-roster-error-kills",
          "seeded: a parent error removes a worker the phone still shows as running",
          ("ErrorKillsRunning",), "ErrorDoesNotRetire", model="phone-roster"),
    _case("phone-roster-retain-revives",
          "seeded: workers_retained puts the timed-out run back in the running roster",
          ("RetainRevives",), "DeadStaysDead", model="phone-roster"),
    _case("phone-roster-count-each-spawn",
          "seeded: a worker that was finished and spawned again occupies two running rows",
          ("CountEachSpawn",), "CountAgrees", model="phone-roster"),
    _case("phone-roster-ready-moves-cursor",
          "seeded: the ready snapshot pulls Earlier back to a sidecar spawn",
          ("ReadyMovesCursor",), "CursorStable", model="phone-roster"),
    *(_case("phone-roster-reach-" + name, "phone roster reachability", witness=witness, model="phone-roster")
      for name, witness in (
          ("timeout", "NeverTimedOut"),
          ("peer", "NeverPeerSurvives"),
          ("respawn", "NeverRespawned"),
          ("cursor", "NeverCursorHeld"),
      )),
    _case("ios-startup-current", "iOS binds static cookie and HTTP flags before the page starts",
          model="ios-startup"),
    _case("ios-startup-sync-prompt",
          "historical, shipped through v0.1.73: the startup script waits on a synchronous config prompt",
          ("SyncConfigPrompt",), "StartupPromptReturns", model="ios-startup"),
    _case("ios-startup-install-after-navigation",
          "seeded: the page runs the bridge script before static config is bound",
          ("InstallAfterNavigation",), "ConfigBeforeScript", model="ios-startup"),
    _case("ios-startup-reach-ready", "witness", witness="NeverReady", model="ios-startup"),
    _case("backup-current", "restore waits until idle; backup may omit work that stays running", model="backup"),
    _case("backup-while-busy", "seeded: removing the idle guard lets a transfer start during other work",
          ("AllowWhileBusy",), "RestoringImpliesIdle", model="backup"),
    _case("backup-ignore-finalizing", "a released runtime is still writing its terminal when the transfer takes ownership",
          ("IgnoreFinalizingWork",), "RestoringImpliesIdle", model="backup"),
    _case("backup-skip-rollback", "seeded: a failed full restore keeps the half-applied snapshot and advances the generation",
          ("SkipRollback",), "SnapshotNeverLost", model="backup"),
    _case("backup-foreign-identity", "seeded: a project restore writes an identity another project already owns",
          ("AllowForeignIdentity",), "ForeignUnchanged", model="backup"),
    _case("backup-reach-commit", "witness", witness="NeverCommitted", model="backup"),
    _case("backup-reach-skip", "witness", witness="NeverOmitted", model="backup"),
    _case("backup-reach-finish-restore", "witness", witness="NeverRestoreAfterFinish", model="backup"),
    _case("backup-reach-skip-finishing", "witness", witness="NeverOmitFinalizing", model="backup"),
    _case("side-chat-current", "side questions stay independent of the running task", model="side-chat"),
    _case("side-chat-main-send", "seeded: sending a side question queues it on the main task",
          ("UseMainSend",), "SideLeavesMainUntouched", model="side-chat"),
    _case("side-chat-rebound-context", "seeded: navigation rebinds the source of a dispatched request",
          ("RebindContext",), "ModelReadsBoundThread", model="side-chat"),
    _case("side-chat-stale-reply", "seeded: a reply settles whichever panel is currently selected",
          ("SkipReplyOwner",), "ReplyMatchesActiveOwner", model="side-chat"),
    _case("side-chat-tools", "seeded: the side model inherits the task's tool surface",
          ("EnableSideTools",), "SideHasNoTools", model="side-chat"),
    _case("side-chat-holds-main", "seeded: a side model call holds the main task's progress lock",
          ("HoldMainDuringModel",), "MainCanAdvanceWhileSideWaits", model="side-chat"),
    _case("side-chat-discard-on-hide", "seeded: closing or switching conversations discards saved side-chat history",
          ("DiscardOnHide",), "SavedHistorySurvivesHide", model="side-chat"),
    *(_case(name, "witness", witness=witness, model="side-chat") for name, witness in (
        ("side-chat-reach-main-progress", "NeverAnswerAcrossMainProgress"),
        ("side-chat-reach-follow-up", "NeverTwoSideAnswers"),
        ("side-chat-reach-late-reply", "NeverLateReplyWithNewRequest"),
        ("side-chat-reach-error-recovery", "NeverRecoverAfterSideFailure"),
    )),
    _case("mobile-side-chat-current", "admitted link owns side chat, and only a terminal reply enters history",
          model="mobile-side-chat"),
    *(_case("mobile-side-chat-" + name, description, (switch,), invariant, model="mobile-side-chat")
      for name, description, switch, invariant in (
        ("unauthorized", "seeded: a side request bypasses work admission", "SkipAdmission", "AuthorizedStart"),
        ("overlap", "seeded: local cancellation admits a second model before host settlement", "AllowOverlapping", "OneJobPerLink"),
        ("foreign-cancel", "seeded: a cancel can stop a different request, thread or link", "IgnoreCancelOwner", "CancelMatchesLinkAndThread"),
        ("keep-retired", "seeded: host retirement leaves the old link side model running", "KeepRetiredJob", "RetiredLinkHasNoJob"),
        ("stale-frame", "seeded: a delayed frame bypasses pending request ownership", "ApplyStaleFrame", "CurrentRequestOwnsFrames"),
        ("same-id-old-link", "seeded: an old link frame matches the same wire ID on the new link", "IgnoreFrameLink", "CurrentRequestOwnsFrames"),
        ("commit-delta", "seeded: a partial delta enters completed history", "CommitDelta", "HistoryRequiresTerminal"),
        ("commit-error", "seeded: a terminal model error enters completed history", "CommitError", "HistoryRequiresTerminal"),
        ("replay", "seeded: reconnect resubmits an interrupted request", "ReplayOnReconnect", "NoReconnectReplay"),
        ("unverified-library", "seeded: reconnect reuses history before verifying the PC data generation", "SkipFreshMeta", "HistoryStaysInLibrary"),
        ("restored-library", "seeded: a new data generation retains the old temporary history", "KeepOldLibraryHistory", "HistoryStaysInLibrary"),
    )),
    *(_case("mobile-side-chat-reach-" + name, "witness", witness=witness, model="mobile-side-chat")
      for name, witness in (
        ("delta", "NeverShowDelta"),
        ("history", "NeverRetainHistoryAcrossReconnect"),
        ("silent-deadline", "NeverReachSilentDeadline"),
        ("follow-up", "NeverFollowUpAfterReconnect"),
        ("late-frame", "NeverDropLateFrameOnNewLink"),
        ("error-retry", "NeverCompleteAfterError"),
    )),
    _case("collection-view-current",
          "a live collection pause stays actionable, and a decline closes until the turn is idle",
          model="collection-view"),
    _case("collection-view-transcript-gate",
          "seeded: the card required the transcript running flag, so a live pause with an idle transcript was stopped",
          ("GateOnTranscriptRunning",), "RunningPauseStaysActionable", model="collection-view"),
    _case("collection-view-decline-idle",
          "seeded: a stored decline used the idle stopped sentence while the turn was still running",
          ("DeclineShownAsIdle",), "StoppedViewIsIdle", model="collection-view"),
    _case("collection-view-decline-closing",
          "seeded: a stored decline did not stay in the closing view while the turn was still running",
          ("DeclineShownAsIdle",), "DeclineWhileRunningIsClosing", model="collection-view"),
    *(_case(name, "witness", witness=witness, model="collection-view") for name, witness in (
        ("collection-view-reach-divergent", "NeverDivergentPause"),
        ("collection-view-reach-closing", "NeverClosing"),
        ("collection-view-reach-idle", "NeverIdleStop"),
    )),
    _case("followup-delivery-current", "One turn-scoped operation inserts and interrupts", model="followup-delivery"),
    _case("followup-delivery-split", "A delayed phone RPC targets the successor",
          ("SplitInterrupt",), "InterruptMatchesDelivery", model="followup-delivery"),
    _case("followup-delivery-queue-answers", "idle queue fallback answers a replacement turn's ask",
          ("QueueFallbackAnswers",), "ExplicitQueueNeverAnswers", model="followup-delivery"),
    _case("followup-delivery-live-missing-input", "claiming a live insertion without writing its complete input loses the row",
          ("LiveSteerWithoutInput",), "DeliveryHasSavedInput", model="followup-delivery"),
    *(_case(name, "witness", witness=witness, model="followup-delivery") for name, witness in (
        ("followup-delivery-reach-now", "NeverInsertNow"),
        ("followup-delivery-reach-next-call", "NeverInsertWithoutInterrupt"),
        ("followup-delivery-reach-other-row", "NeverKeepOtherRow"),
        ("followup-delivery-reach-queue-behind-ask", "NeverQueueBehindAsk"),
        ("followup-delivery-reach-start-after-idle", "NeverStartAfterIdle"),
    )),
    _case("collection-admission-current",
          "resume withdraws its waiter before the lock drops, and a later decline is refused",
          model="collection-admission"),
    _case("collection-admission-release-later",
          "observed: the resume receipt drops the runtime lock before the waiter is withdrawn",
          ("ReleaseAdmissionLater",), "AdmissionClosedAfterResume", model="collection-admission"),
    _case("collection-admission-decline-skips-log",
          "observed: a human decline appends its receipt without reading an already stored resume",
          ("ReleaseAdmissionLater", "DeclineSkipsLog"), "NoDeclineAfterResume", model="collection-admission"),
    _case("collection-admission-stop-ignored",
          "seeded: a durable Stop does not block the automatic resume receipt",
          ("StopIgnored",), "StopPrecedesResume", model="collection-admission"),
    *(_case(name, "witness", witness=witness, model="collection-admission") for name, witness in (
        ("collection-admission-reach-resume", "NeverResumeCommitted"),
        ("collection-admission-reach-decline", "NeverDeclineWins"),
        ("collection-admission-reach-late-decline", "NeverLateDeclineRefused"),
        ("collection-admission-reach-stop", "NeverStopBlocksResume"),
    )),
    _case("worker-progress-current",
          "progress leaves the explicitly resumed generation pending in the same turn",
          model="worker-progress"),
    _case("worker-progress-release-as-final",
          "seeded: publishing progress incorrectly finishes its turn",
          ("ReleaseAsFinal",), "CompletionRequiresCollection", model="worker-progress"),
    _case("worker-progress-existing-card",
          "seeded: the ordinary completion gate withholds progress and opens a collection card",
          ("WithholdProgress",), "VerifiedProgressYieldsNoCard", model="worker-progress"),
    _case("worker-progress-reach-published", "witness", witness="NeverPublished", model="worker-progress"),
    _case("goal-final-wait-current",
          "a final goal waits again for the next running generation; an ordinary turn does not",
          model="goal-final-wait"),
    _case("goal-final-wait-freeze-human",
          "seeded: the one ordinary wake also freezes the next running goal generation behind a human card",
          ("FreezeAfterOneWake",), "RunningGoalDoesNotAskHuman", model="goal-final-wait"),
    _case("goal-final-wait-freeze-stuck",
          "seeded: that human card stays after the running goal generation finishes",
          ("FreezeAfterOneWake",), "GoalFinishDoesNotStick", model="goal-final-wait"),
    *(_case(name, "witness", witness=witness, model="goal-final-wait") for name, witness in (
        ("goal-final-wait-reach-two", "NeverTwoGoalWaits"),
        ("goal-final-wait-reach-ordinary-human", "NeverOrdinaryRunningHuman"),
        ("goal-final-wait-reach-stop", "NeverStopBeforeCollection"),
        ("goal-final-wait-reach-collected", "NeverGoalCollected"),
    )),
    _case("route-current", "three confirmed route refusals fail the call without a model retry",
          model="route"),
    _case("scheduled-report-backlog-current", "an upgrade settles all original call identities", model="scheduled-report-backlog"),
    _case("scheduled-report-backlog-republish", "observed: handoff publishes every pending duplicate",
          ("SeparateDuplicates",), "OnePublication", model="scheduled-report-backlog"),
    _case("scheduled-report-backlog-boundary", "seeded: merge across a new inspection",
          ("IgnoreBoundary",), "SeparateWork", model="scheduled-report-backlog"),
    _case("scheduled-report-backlog-action", "seeded: merge different cadence changes",
          ("IgnoreAction",), "SeparateWork", model="scheduled-report-backlog"),
    _case("scheduled-report-backlog-receipt", "seeded: lose a real call during grouped verification",
          ("DropReceipt",), "RetainCalls", model="scheduled-report-backlog"),
    _case("scheduled-report-backlog-group", "both receipts settle with a single publication",
          witness="NeverGrouped", model="scheduled-report-backlog"),
    _case("scheduled-report-backlog-distinct", "independent reports both publish",
          witness="NeverDistinct", model="scheduled-report-backlog"),
    _case("scheduled-report-loop-current", "a report-only loop yields to verification", model="scheduled-report-loop"),
    _case("scheduled-report-loop-id", "observed: fresh call IDs create duplicate private reports",
          ("CallIDOnly",), "OneCandidatePerFinding", model="scheduled-report-loop"),
    _case("scheduled-report-loop-delay", "observed: repeated interval edits postpone the next check",
          ("MoveDeadline",), "OneDeadline", model="scheduled-report-loop"),
    _case("scheduled-report-loop-request", "observed: successful reports keep requesting the manager",
          ("KeepRequesting",), "BoundedRequests", model="scheduled-report-loop"),
    _case("scheduled-report-loop-repeat", "duplicate reaches verification once",
          witness="NeverSettledDuplicate", model="scheduled-report-loop"),
    _case("scheduled-report-loop-distinct", "different reports reach independent verification",
          witness="NeverSettledDistinct", model="scheduled-report-loop"),
    _case("scheduled-outcome-current", "only eligible, confirmed preambles count against their recurring check",
          model="scheduled-outcome"),
    _case("scheduled-outcome-publish", "observed: an announcement was accepted as the entire result",
          ("PublishPreamble",), "RejectPreamble", model="scheduled-outcome"),
    _case("scheduled-outcome-no-limit", "observed: the same recurring check kept firing without a result",
          ("IgnoreLimit",), "PauseAtLimit", model="scheduled-outcome"),
    _case("scheduled-outcome-carry", "seeded: counting across a different result",
          ("CarryAcrossResult",), "ConsecutiveOnly", model="scheduled-outcome"),
    _case("scheduled-outcome-stale", "seeded: a late outcome counts against an edited task",
          ("IgnoreOwner",), "OnlyCurrentRunCounts", model="scheduled-outcome"),
    *(_case("scheduled-outcome-reach-" + name, "witness", witness=witness, model="scheduled-outcome")
      for name, witness in (("result", "NeverTextResult"), ("paused", "NeverPaused"), ("resumed", "NeverResumed"))),
    _case("scheduled-check-correction-current", "the original turn owns one durable empty-reply correction",
          model="scheduled-check-correction"),
    _case("scheduled-check-correction-forget", "observed: restoring a turn resets its in-memory empty-reply correction",
          ("ForgetSpentOnRestart",), "OneCorrectionPerTurn", model="scheduled-check-correction"),
    _case("scheduled-check-correction-write", "observed: recording failure still dispatches a corrective request",
          ("DispatchOnWriteFailure",), "CorrectionRequiresReceipt", model="scheduled-check-correction"),
    *(_case("scheduled-check-correction-reach-" + name, "witness", witness=witness,
            model="scheduled-check-correction")
      for name, witness in (
        ("corrected", "NeverCorrected"),
        ("empty-after-replacement", "NeverEmptyAfterReplacement"),
        ("write-refused", "NeverWriteRefused"),
        ("stopped-after-admission", "NeverStoppedAfterAdmission"),
    )),
    _case("route-unbounded", "historical, shipped through v0.1.69: a confirmed route refusal kept the same call waiting",
          ("UnboundedRouteRecovery",), "RouteRefusalStops", model="route"),
    _case("route-exhaustion-retries", "seeded: a capped route refusal is classified as another model retry",
          ("ExhaustionStartsModelRetry",), "NoRetryAfterExhaustion", model="route"),
    *(_case(name, "witness", witness=witness, model="route") for name, witness in (
        ("route-reach-failed", "NeverFailed"),
        ("route-reach-recovered", "NeverRecovered"),
        ("route-reach-cancelled", "NeverCancelled"),
        ("route-reach-other", "NeverOtherError"),
    )),
    _case("gateway-responses-current", "stream terminal and replay decisions preserve request ownership",
          model="gateway-responses"),
    *(_case("gateway-responses-" + name, source, (switch,), invariant, model="gateway-responses")
      for name, source, switch, invariant in (
        ("replay-hosted", "observed: desktop retries a transport failure after seeing hosted dispatch",
         "ReplayAfterHostedWork", "ObservedWorkIsNotReplayed"),
        ("replay-reported", "observed: after hosted dispatch a reported failure reads like a retryable transport error",
         "ReplayReportedFailure", "ObservedWorkIsNotReplayed"),
        ("forget-settled", "seeded: settling the tool clears the last evidence of hosted work",
         "ForgetSettledWork", "ObservedWorkIsNotReplayed"),
        ("trust-foreign", "seeded: a lifecycle frame for a different request blocks normal recovery",
         "TrustForeignReceipt", "ForeignReceiptCannotFence"),
        ("eof-success", "observed: phone reports a clean EOF without a Responses terminal as success",
         "EOFIsSuccess", "SuccessRequiresTerminal"),
        ("linger-completed", "observed: phone waits for EOF after a complete response",
         "WaitAfterCompleted", "CompletedReleasesBody"),
        ("ambiguous-fallback", "observed: phone posts to Chat after losing the Responses headers",
         "FallbackAfterAmbiguousPost", "FallbackRequiresRejection"),
        ("ambiguous-reconnect", "observed: desktop reconnect posts again after the server accepted the body but sent no headers",
         "ReconnectAfterHeaderTimeout", "HeaderTimeoutDoesNotReplay"),
        ("retry-after-stop", "seeded: a queued recovery dispatches after Stop",
         "RetryAfterStop", "StopPreventsDispatch"),
        ("late-stop", "observed: cancellation after decoding a terminal failure hides its cause",
         "ReplaceTerminalWithStop", "ObservedTerminalKeepsCause"),
        ("replay-state-commit", "observed: an HTTP 503 after model execution starts generic model retry",
         "ReplayStateCommitFailure", "StateCommitStopsReplay"),
        ("replay-logging-refusal", "observed: an ambiguous Gateway logging 503 starts generic model retry",
         "ReplayLoggingRefusal", "LoggingRefusalStopsReplay"),
    )),
    *(_case("gateway-responses-reach-" + name, "witness", witness=witness, model="gateway-responses")
      for name, witness in (
        ("active-tool-eof", "NeverInterruptedRunning"),
        ("settled-tool-timeout", "NeverInterruptedSettled"),
        ("desktop-retry", "NeverOrdinaryReplay"),
        ("continuation-refusal", "NeverContinuationRefusal"),
        ("logging-refusal", "NeverLoggingRefusal"),
        ("foreign-then-retry", "NeverForeignAndRetry"),
        ("explicit-failure", "NeverHostedFailure"),
        ("phone-completed", "NeverPhoneCompleted"),
        ("phone-fallback", "NeverPhoneFallback"),
        ("lost-headers", "NeverLostHeaders"),
        ("desktop-header-timeout", "NeverDesktopHeaderTimeout"),
        ("stop-after-retry", "NeverStopAfterRetry"),
        ("stop-before-retry", "NeverStopBeforeRetry"),
        ("late-stop-keeps-failure", "NeverLateStopAfterFailure"),
    )),
    _case("gateway-completion-current", "reconcile each terminal snapshot with the corresponding deltas",
          model="gateway-completion"),
    _case("gateway-completion-drop-snapshot", "observed: a delta on either channel hides both terminal snapshots",
          ("DropSnapshotAfterAnyDelta",), "CompatibleSnapshotIsComplete", model="gateway-completion"),
    _case("gateway-completion-overwrite-conflict", "seeded: conflicting terminal text replaces streamed text",
          ("OverwriteConflict",), "AlreadyVisibleIsPreserved", model="gateway-completion"),
    *(_case("gateway-completion-reach-" + name, "witness", witness=witness, model="gateway-completion")
      for name, witness in (
        ("terminal-only-answer", "NeverTerminalOnlyAnswer"),
        ("answer-suffix", "NeverAnswerSuffix"),
        ("conflict-ignored", "NeverConflictIgnored"),
    )),
    _case("renderer-recovery-current",
          "a flat visible body fails paint; an unknown capture does not; one foreground reload precedes a successor",
          model="renderer-recovery"),
    _case("renderer-recovery-unverified-paint",
          "a nonempty WebKit image without current challenge pixels renews health",
          ("AcceptUnverifiedPaint",), "HealthRequiresCurrentPaint", model="renderer-recovery"),
    _case("renderer-recovery-ignore-presented",
          "historical, shipped through v0.1.77: a matching WebKit snapshot counted as healthy paint while the visible body stayed flat",
          ("IgnorePresentedFrame",), "VisibleFlatIsNotHealthy", model="renderer-recovery"),
    _case("renderer-recovery-unknown-as-flat",
          "seeded: a missed, hidden or refused capture counts as a blank body",
          ("UnknownCountsAsFlat",), "UnknownPreservesSnapshot", model="renderer-recovery"),
    _case("renderer-recovery-skip-reload",
          "seeded: a flat body opens a successor without the one reload",
          ("BlankSkipsReload",), "ReplacementFollowsReload", model="renderer-recovery"),
    _case("renderer-recovery-background-spends",
          "seeded: a failure spends the recovery budget while the window is away",
          ("BackgroundSpendsRecovery",), "RecoveryStaysInForeground", model="renderer-recovery"),
    *(_case(name, "witness", witness=witness, model="renderer-recovery") for name, witness in (
        ("renderer-recovery-reach-content", "NeverHealthyContent"),
        ("renderer-recovery-reach-blank", "NeverBlank"),
        ("renderer-recovery-reach-reload", "NeverReloaded"),
        ("renderer-recovery-reach-replace", "NeverReplaced"),
        ("renderer-recovery-reach-unknown", "NeverUnknownHealthy"),
    )),
    _case("diagram-paint-current",
          "a Mermaid SVG becomes an image only when every paint axis is inside its budget",
          model="diagram-paint"),
    *(_case(name, source, (switch,), invariant, model="diagram-paint")
      for name, source, switch, invariant in (
        ("diagram-paint-ignore-edge", "seeded: an edge past the budget is still mounted",
         "IgnoreEdge", "MountedEdge"),
        ("diagram-paint-ignore-pixels", "seeded: a legal edge with too much area is still mounted",
         "IgnorePixels", "MountedPixels"),
        ("diagram-paint-ignore-elements", "seeded: an element tree past the budget is still mounted",
         "IgnoreElements", "MountedElements"),
        ("diagram-paint-ignore-text", "seeded: a text run past the budget is still mounted",
         "IgnoreText", "MountedText"),
        ("diagram-paint-ignore-bytes", "seeded: a document past the byte budget is still mounted",
         "IgnoreBytes", "MountedBytes"),
    )),
    *(_case(name, "witness", witness=witness, model="diagram-paint")
      for name, witness in (
        ("diagram-paint-reach-mount", "NeverMounted"),
        ("diagram-paint-reach-source", "NeverSource"),
    )),
    _case("installed-skills-current", "validate, publish and detach whole project skill bundles",
          model="installed-skills"),
    *(_case(name, source, (switch,), invariant, model="installed-skills")
      for name, source, switch, invariant in (
        ("installed-skills-unvalidated", "seeded: publish an unvalidated stage",
         "PublishWithoutValidation", "VisibleBundleValidated"),
        ("installed-skills-overwrite", "seeded: a second installer overwrites the published package",
         "PublishOverExisting", "ExistingBundlePreserved"),
        ("installed-skills-cleanup-visible", "seeded: keep the retired package visible during cleanup",
         "CleanupBeforeHide", "RemovedBundleHidden"),
        ("installed-skills-cross-project", "seeded: load falls back to another project",
         "ReadOtherProject", "ReadIsProjectScoped"),
        ("installed-skills-learned-fallback", "seeded: load falls back to a same-named learned skill",
         "LoadFallsBackToLearned", "LoadIsExternalOnly"),
        ("installed-skills-list-body", "seeded: listing includes the instruction body",
         "ListIncludesBody", "ListDisclosesMetadataOnly"),
        ("installed-skills-review-rewrites", "seeded: learned review rewrites an installed bundle",
         "ReviewTouchesInstall", "ReviewPreservesInstalled"),
        ("installed-skills-publish-after-project-delete", "seeded: a staged upload ignores project deletion",
         "PublishAfterProjectDeletion", "ProjectDeletionIsFinal"),
    )),
    *(_case(name, "witness", witness=witness, model="installed-skills") for name, witness in (
        ("installed-skills-reach-list", "NeverInstalledList"),
        ("installed-skills-reach-load", "NeverInstalledLoad"),
        ("installed-skills-reach-invalid", "NeverInvalidStage"),
        ("installed-skills-reach-install-race", "NeverCompetingInstalls"),
        ("installed-skills-reach-learned-coexistence", "NeverSameNameLearnedAndInstalled"),
        ("installed-skills-reach-learned-load-miss", "NeverLearnedOnlyLoadMiss"),
        ("installed-skills-reach-two-projects", "NeverSameNameAcrossProjects"),
        ("installed-skills-reach-hidden-view", "NeverDetachedLookup"),
        ("installed-skills-reach-reinstall", "NeverReinstalledWithPendingCleanup"),
        ("installed-skills-reach-delete-with-stage", "NeverDeletedWithStagedUpload"),
    )),
    _case("peer-inventory-current", "UID separates reused PIDs; terminal claims still required", model="peer-inventory"),
    _case("peer-inventory-numeric-pid", "old numeric PID attributes foreign children to dead queue",
          ("NumericPIDOwnsChildren",), "ForeignReuseDoesNotBlock", model="peer-inventory"),
    _case("peer-inventory-claims", "missing or live effect receipt is ignored",
          ("IgnoreClaims",), "ClaimsRequired", model="peer-inventory"),
    _case("peer-inventory-owned-children", "same-UID ambiguous children are ignored",
          ("IgnoreSameUIDChildren",), "SameUIDChildrenRefuse", model="peer-inventory"),
    _case("peer-inventory-active", "an active controller is mistaken for dead history",
          ("IgnoreActiveController",), "ActiveControllerBusy", model="peer-inventory"),
    _case("peer-inventory-reach-quiet", "witness", witness="NeverForeignQuiet", model="peer-inventory"),
    _case("peer-inventory-reach-refusal", "witness", witness="NeverUnresolvedRefused", model="peer-inventory"),
    _case("device-login-current", "validated manual login and explicit host browser launch", model="device-login"),
    _case("device-login-browser-required", "old browser gate refuses a headless login",
          ("RequireBrowser",), "ManualLoginAvailable", model="device-login"),
    _case("device-login-unsafe-url", "unvalidated Gateway URL reaches local status",
          ("PublishUnsafe",), "OnlyValidatedURL", model="device-login"),
    _case("device-login-terminal-url", "terminal status retains a pending link",
          ("RetainTerminalURL",), "TerminalHidesURL", model="device-login"),
    _case("device-login-bypass", "credentials activate without human approval",
          ("BypassApproval",), "ApprovalRequired", model="device-login"),
    _case("device-login-unrequested-launch", "observed: login invokes an available host launcher without launch intent",
          ("LaunchWithoutOptIn",), "BrowserLaunchRequiresOptIn", model="device-login"),
    *(_case(name, "witness", witness=witness, model="device-login") for name, witness in (
        ("device-login-reach-manual", "NeverManualAuthorized"),
        ("device-login-reach-default-with-launcher", "NeverDefaultAuthorizedWithLauncher"),
        ("device-login-reach-opted-in-launch", "NeverOptedInLaunch"),
        ("device-login-reach-opted-in-fallback", "NeverOptedInFallback"),
        ("device-login-reach-unsafe", "NeverUnsafeRejected"),
        ("device-login-reach-cancel", "NeverCancelledPending"),
    )),
    _case("linux-release-current", "two validated architecture archives; exact runtime receipts and immutable public bytes", model="linux-release"),
    _case("linux-release-arm-only", "original release only supports arm64", ("ArmOnly",), "BothArchitecturesSupported", model="linux-release"),
    _case("linux-release-machine", "archive name disagrees with ELF machine", ("IgnoreMachine",), "MachineMatchesName", model="linux-release"),
    _case("linux-release-receipt", "new upload lacks matching architecture/source/bytes evidence", ("IgnoreReceipt",), "ReceiptMatchesNewUpload", model="linux-release"),
    _case("linux-release-rebuild", "partial publication rebuilds existing public bytes", ("RebuildPublic",), "PublicBytesPreserved", model="linux-release"),
    *(_case(name, "witness", witness=witness, model="linux-release") for name, witness in (
        ("linux-release-reach-amd64", "NeverAMD64Uploaded"),
        ("linux-release-reach-arm64", "NeverARM64Uploaded"),
        ("linux-release-reach-retry", "NeverPublicRetry"),
    )),
    _case("account-current", "publish rechecks the credential and login or logout seals the catalog",
          model="account"),
    _case("account-stale-observation", "a fetch publishes the credential it observed after that credential changed",
          ("StaleObservation",), "PublishedAgrees", model="account"),
    _case("account-unsealed-logout", "logout changes the credential and leaves the previous catalog published",
          ("UnsealedLogout",), "PublishedAgrees", model="account"),
    *(_case(name, "witness", witness=witness, model="account") for name, witness in (
        ("account-reach-sign-out", "NeverSignedOut"),
        ("account-reach-in-flight", "NeverInFlight"),
        ("account-reach-other-account", "NeverOtherAccount"),
    )),
    _case("default-source-current", "the settings badge matches the engine starting source and a ready server catalog is selectable",
          model="default-source"),
    _case("default-source-badge-ignores-source", "the own-provider list marked models.default while new conversations started on the server",
          ("BadgeIgnoresSource",), "BadgeMatchesStart", model="default-source"),
    _case("default-source-choice-hidden", "a ready server catalog had no selectable default row beside the own providers",
          ("ServerChoiceHidden",), "ServerChoiceVisible", model="default-source"),
    _case("default-source-official-keeps-own", "official presentation still started a new conversation on the stored own provider",
          ("OfficialKeepsOwnProviders",), "OfficialStartsOnServer", model="default-source"),
    _case("default-source-official-lists-own", "official presentation still offered the own providers beside the official model",
          ("OfficialListsOwnProviders",), "OfficialHidesOwnProviders", model="default-source"),
    *(_case(name, "witness", witness=witness, model="default-source") for name, witness in (
        ("default-source-reach-ready", "NeverReady"),
        ("default-source-reach-provider", "NeverProvider"),
        ("default-source-reach-server", "NeverServerStart"),
        ("default-source-reach-official", "NeverOfficial"),
    )),
    _case("manager-commentary-current", "admit ordinary commentary before its tool",
          model="manager-commentary"),
    _case("manager-commentary-historical-defer", "historical 56ae732: defer ordinary commentary until the run ends",
          ("DeferOrdinary",), "OrdinaryBeforeTool", model="manager-commentary"),
    _case("manager-commentary-publish-private", "publish a private candidate before terminal admission",
          ("PublishPrivate",), "PrivateProseNotPublic", model="manager-commentary"),
    _case("manager-commentary-private-history", "keep unadmitted prose in the next model request",
          ("KeepPrivateInHistory",), "PrivateProseNotInHistory", model="manager-commentary"),
    _case("manager-commentary-no-evidence", "accept a terminal claim without matching durable evidence",
          ("AcceptWithoutEvidence",), "ClaimAdmissionHasEvidence", model="manager-commentary"),
    _case("manager-commentary-after-stop", "append commentary after Stop acknowledged",
          ("PublishAfterStop",), "StopKeepsPublishedPrefix", model="manager-commentary"),
    *(_case(name, "witness", witness=witness, model="manager-commentary") for name, witness in (
        ("manager-commentary-reach-two-rounds", "NeverTwoOrdinaryRounds"),
        ("manager-commentary-reach-private-claim-tool", "NeverPrivateClaimAndToolProgress"),
        ("manager-commentary-reach-terminal-verified-claim", "NeverTerminalVerifiedClaim"),
    )),
    _case("schedule-answer-current", "grounded external observations and checked local claims",
          model="schedule-answer"),
    *(_case("schedule-answer-" + name, source, (switch,), invariant, model="schedule-answer")
      for name, source, switch, invariant in (
          ("external-mislabelled", "observed: the extractor presented external polling as a local claim",
           "TreatExternalAsLocal", "ExternalOnlyAvoidsCorrection"),
          ("external-mislabelled-twice", "observed: the corrected external observation was refused again",
           "TreatExternalAsLocal", "ExternalOnlyDoesNotFail"),
          ("mixed-bypass", "seeded: an external observation exempts a separate local claim",
           "ExternalSkipsLocal", "LocalPublicationRequiresEvidence"),
          ("invalid-external", "seeded: accept an external item with no witness or a local schedule ID",
           "TrustInvalidExternal", "MalformedExternalStaysPrivate"),
          ("external-new-required", "observed: the model omitted the app arming field for an external observation",
           "RequireExternalNew", "ExternalDoesNotRequireNew"),
          ("local-new-optional", "seeded: admit a concrete current local claim without an arming flag",
           "PermitMissingLocalNew", "MissingLocalNewStaysPrivate"),
          ("stale-row", "seeded: the selected row changes after verification but before publication",
           "SkipCommitRecheck", "PublishedLocalUsesCurrentRow"),
    )),
    *(_case("schedule-answer-reach-" + name, "witness", witness=witness, model="schedule-answer")
      for name, witness in (
          ("external", "NeverExternalPublishedWithoutSchedule"),
          ("mixed-corrected", "NeverCorrectedMixedPublished"),
          ("mixed-verified", "NeverVerifiedMixedPublished"),
          ("stale-refused", "NeverStaleLocalRefused"),
          ("mixed-refused-twice", "NeverRepeatedMixedFailed"),
    )),
    _case("schedule-report-final-current", "the independent final still needs its own check after report refusal",
          model="schedule-report-final"),
    _case("schedule-report-final-hides-final", "observed: a private report refusal spends a rewrite on an unchecked final",
          ("ReportRefusalHidesFinal",), "VerifiedFinalNeedsNoCorrection", model="schedule-report-final"),
    _case("schedule-report-final-trusts-final", "seeded: proceeding after a report refusal bypasses final verification",
          ("ReportRefusalTrustsFinal",), "FinalPublicationRequiresCheck", model="schedule-report-final"),
    *(_case("schedule-report-final-reach-" + name, "witness", witness=witness, model="schedule-report-final")
      for name, witness in (
          ("verified", "NeverVerifiedFinalAfterRefusal"),
          ("unsupported", "NeverUnverifiedFinalRefused"),
          ("empty", "NeverEmptyFinalRequiresCorrection"),
          ("unavailable", "NeverUnavailableReportBlocksFinal"),
          ("stop", "NeverStopAfterFinalCheck"),
    )),
    # Real UI-ID callback scheduling witness; target remains a pre-code model gate.
    _askpub("askpub-knownfault-publication", "observed clean EOF lost after actual checkpoint/cancel",
            ("LateConsumerCancelMasksEOF", "WaiterUsesStoreIdentityOnly"), "ExecutedCleanCallPublishedWhenUIDone"),
    _askpub("askpub-knownfault-waiter-identity", "actual compose ID present but waiter/store ID empty",
            ("LateConsumerCancelMasksEOF", "WaiterUsesStoreIdentityOnly"), "WaiterKeepsContextIdentity"),
    _askpub("askpub-knownfault-checkpoint-identity", "actual pending-ask checkpoint kept an empty ID",
            ("LateConsumerCancelMasksEOF", "WaiterUsesStoreIdentityOnly"), "CheckpointPendingKeepsIdentity"),
    _askpub("askpub-target-current", "proposed target: source fact and actual context identity retained"),
    _askpub("askpub-control-external", "external effect still needs a genuine result receipt", model="ask-publication-external"),
    _askpub("askpub-control-finish", "finish-present excludes missing-finish classification branch",
            ("LateConsumerCancelMasksEOF",), model="ask-publication-finish"),
    _askpub("askpub-current-finish", "current finish-present input checks every safety property",
            model="ask-publication-finish"),
    _askpub("askpub-control-source-error", "source failure cannot invent a tool call", model="ask-publication-error"),
    _askpub("askpub-control-incomplete", "incomplete arguments cannot invent a complete call", model="ask-publication-incomplete"),
    _askpub("askpub-reach-executed-before-publication", "witness", witness="NeverExecutedBeforePublication"),
    _askpub("askpub-reach-accepted-before-publication", "target reachability, not an observed answer-ACK fault",
            witness="NeverAcceptedBeforePublication"),
    _askpub("askpub-reach-late-owner-cancel", "witness", witness="NeverLateOwnerCancel"),
    _askpub("askpub-reach-pending-checkpoint", "witness", witness="NeverPendingCheckpoint"),
    _askpub("askpub-reach-external-unknown", "witness", witness="NeverExternalUnknown", model="ask-publication-external"),
    _askpub("askpub-reach-finish-late-drain", "witness",
            witness="NeverFinishLateDrain", model="ask-publication-finish"),
    _askpub("askpub-reach-source-error", "witness", witness="NeverErrorDrain", model="ask-publication-error"),
    _askpub("askpub-reach-incomplete", "witness", witness="NeverIncompleteDrain", model="ask-publication-incomplete"),
    _case("worker-stream-recovery-current", "one worker resumes from the failed model round", model="worker-stream-recovery"),
    _case("worker-stream-recovery-original-failure", "the original worker terminates on its first peer reset",
          ("EndOnFirstReset",), "FirstResetDoesNotFinish", model="worker-stream-recovery"),
    _case("worker-stream-recovery-repeat-tool", "a retry from the task start repeats a settled tool",
          ("ReplayFromStart",), "PreviousToolStaysSettled", model="worker-stream-recovery"),
    _case("worker-stream-recovery-early-receipt", "recovery is displayed before the replacement response",
          ("RecoverBeforeResponse",), "ReplacementResponsePrecedesRecovery", model="worker-stream-recovery"),
    _case("worker-stream-recovery-reaches-replacement", "witness", witness="NeverReplacement", model="worker-stream-recovery"),
    _case("generation-recovery-current", "joined typed-cap runner before same-Registry recovery", model="generation-recovery"),
    _case("generation-recovery-no-join", "known scheduler-injected old AfterModel SetHistory overwrites a later real Registry/HTTP RunWith",
          ("NoJoin",), "RecoveredHistoryOwnsEpoch", model="generation-recovery"),
    _case("generation-recovery-reach-recovery", "witness", witness="NeverRecovery", model="generation-recovery"),
    _case("generation-recovery-reach-cancel-after-claim", "witness", witness="NeverCancelledAfterClaim", model="generation-recovery"),
    _case("generation-recovery-reach-second-cap", "witness", witness="NeverSecondCap", model="generation-recovery"),
    _case("worker-generation-receipts-current", "lifecycle receipts retain the admitted worker invocation",
          model="worker-generation-receipts"),
    *(_case("worker-generation-receipts-" + name, source, (switch,), invariant, model="worker-generation-receipts")
      for name, source, switch, invariant in (
          ("start-omits-owner", "observed: adapter start drops the prepared stream's worker generation",
           "LoseStartGeneration", "StartBelongsToWorker"),
          ("adapter-terminal-omits-owner", "observed: an early adapter terminal also loses the worker generation",
           "LoseAdapterTerminalGeneration", "TerminalBelongsToWorker"),
          ("pending-terminal-omits-owner", "observed: pending cancellation reconstructs an ownerless accumulator",
           "LosePendingGeneration", "TerminalBelongsToWorker"),
    )),
    *(_case("worker-generation-receipts-reach-" + name, "witness", witness=witness, model="worker-generation-receipts")
      for name, witness in (
          ("resumed-rejection", "NeverResumedRejection"),
          ("pending-cancellation", "NeverPendingCancellation"),
          ("generate-success", "NeverGenerateSuccess"),
          ("stream-success", "NeverStreamSuccess"),
    )),
    _case("headless-web-unheld", "pre-170: serveWeb reports ready but never holds presence",
          ("HeadlessWaiterUnheld",), "WindowHasEngine"),
    _case("followup-drop", "queued follow-up can be deleted while replacement restores or backup owns data",
          ("DropFollowupWhileUnavailable",), "FollowupDropRequiresReady"),
    _case("idle-ignores-host-update", "a confirmed download loses its engine after the phone disconnects",
          ("IgnoreHostUpdateHold",), "HostUpdateKeepsEngine"),
    _case("handoff-ignores-host-transfer", "an update which finished downloading freezes the engine during a backup",
          ("HandoffIgnoresTransfer",), "HandoffRespectsTransfer"),
    _case("reach-admitted-host-update", "an operation obtains its host-owned hold", witness="NeverAdmittedHostUpdate"),
    _case("linux-host-recovery-current", "durable supervisor with isolated trial, paired proof and boot reconciliation", model="linux-host-recovery"),
    _case("linux-host-recovery-portable", "old installation relied on the volatile updater instead of a boot owner",
          ("NoBootOwner",), "BootOwnerRequired", model="linux-host-recovery"),
    _case("linux-host-recovery-pipe-only", "old installation lost its plan if the coordinator was killed",
          ("SkipJournal",), "TrialHasDurablePlan", model="linux-host-recovery"),
    _case("linux-host-recovery-open-original", "a failed successor had already opened live data",
          ("TouchOriginal",), "RetainOriginal", model="linux-host-recovery"),
    _case("linux-host-recovery-loopback", "loopback ready did not establish the original phone could reconnect",
          ("LoopbackOnly",), "CommitRequiresPair", model="linux-host-recovery"),
    _case("linux-host-recovery-before-sync", "candidate executes work before promotion is durable",
          ("ActivateBeforeSync",), "EffectsRequireCommittedCandidate", model="linux-host-recovery"),
    _case("linux-host-recovery-discard-work", "a reboot downgrades after the promoted engine admitted new work",
          ("RestoreAfterCommit",), "EffectsRequireCommittedCandidate", model="linux-host-recovery"),
    _case("linux-host-recovery-second-writer", "an ordinary launcher competes with the snapshot owner",
          ("CompetingLauncher",), "OneWriter", model="linux-host-recovery"),
    _case("linux-host-recovery-port-theft", "closing the listener with the old engine lets a competing process bind the port",
          ("DropListener",), "RetainedListener", model="linux-host-recovery"),
    _case("linux-host-recovery-orphan-copy", "power loss while copying left a snapshot with no durable owner",
          ("CopyBeforeRecord",), "CloneHasDurableOwner", model="linux-host-recovery"),
    _case("linux-host-recovery-reach-partial-copy-boot", "the previous engine starts while partial-copy disposal remains pending",
          witness="NeverBootedWithPartialCopy", model="linux-host-recovery"),
    _case("linux-host-recovery-reach-rollback", "witness", witness="NeverRolledBack", model="linux-host-recovery"),
    _case("linux-host-recovery-reach-committed-boot", "witness", witness="NeverBootedCommitted", model="linux-host-recovery"),
    _case("linux-host-data-exchange-current", "journaled directory moves preserve both trees across power loss",
          model="linux-host-data-exchange"),
    _case("linux-host-data-exchange-open-before-sync", "an engine starts on a partly moved or unsynced tree",
          ("OpenBeforeSync",), "EngineUsesSyncedLayout", model="linux-host-data-exchange"),
    _case("linux-host-data-exchange-move-before-record", "a directory is moved before both identities are durable",
          ("MoveBeforeJournal",), "TrialBeforeRename", model="linux-host-data-exchange"),
    _case("linux-host-data-exchange-restore-committed", "boot moves the confirmed image's data after it can admit writes",
          ("RestoreCommitted",), "CommittedCandidate", model="linux-host-data-exchange"),
    _case("linux-host-data-exchange-reach-missing-live", "a power loss can leave the live name unoccupied",
          witness="NeverMissingLive", model="linux-host-data-exchange"),
    _case("linux-host-data-exchange-reach-original", "an unconfirmed trial can return to its original tree",
          witness="NeverRestoredOriginal", model="linux-host-data-exchange"),
    _case("linux-host-data-exchange-reach-committed-boot", "a committed placement survives boot",
          witness="NeverBootedCommitted", model="linux-host-data-exchange"),
    _case("linux-host-install-current", "explicit authorization and guarded handoff to the enabled boot owner", model="linux-host-install"),
    _case("linux-host-install-implicit-elevation", "ordinary launch writes the system service without consent",
          ("EnableWithoutConsent",), "ConsentBeforeEnable", model="linux-host-install"),
    _case("linux-host-install-retire-first", "the old engine exits before setting up boot recovery",
          ("RetireWithoutBoot",), "BootBeforeRetire", model="linux-host-install"),
    _case("linux-host-install-second-writer", "a standalone launcher wins the race and the installer adopts anyway",
          ("SkipIdleRecheck",), "SingleOwner", model="linux-host-install"),
    _case("linux-host-install-reach-adoption", "the checkpointed standalone engine becomes supervised",
          witness="NeverAdopted", model="linux-host-install"),
    _case("linux-host-install-reach-boot-recovery", "power loss after enabling is recoverable before installer completion",
          witness="NeverBootedBeforeExplicitRetire", model="linux-host-install"),
    _case("current", "current design: every switch off"),
    _case("restore-superseded-failure", "a previous manager error closes the active retry at startup",
          ("IgnoreFailureRetry",), "RestoreLatestAttempt"),
    _case("reach-resumable-retry", "a retry supersedes a manager failure", witness="NeverResumableRetry"),
    _case("reach-settled-retry", "a new terminal settles the retry", witness="NeverSettledRetry"),
    _case("restore-owner-checked-late", "tagged project checked only after runtime occupation",
          ("RestoreOwnerCheckedLate",), "RestoreOwnsProject"),
    _case("reach-refused-foreign-runtime", "witness", witness="NeverRefusedForeignRuntime"),
    _case("reach-refused-panel-recovery", "panel storage/identity failure refuses only this conversation before runtime occupancy", witness="NeverRefusedPanelRecovery"),
    # Historical: the shipped code before these commits had the behaviour.
    _case("pre-d77e8d4", "historical, before d77e8d4: the restart deadline bounded the replacement "
          "child, which restored every task before publishing its lease",
          ("DeadlineKillsChild", "RestoreBeforeListen"), "CheckpointHasOwner"),
    _case("deadline-kills-child", "historical part of d77e8d4: only the deadline kill",
          ("DeadlineKillsChild",), "CheckpointHasOwner"),
    _case("windows-stop-before-consent", "freezing a legacy engine while UAC is waiting",
          ("StopBeforeConsent",), "StopDenialPreservesService"),
    _case("windows-elevated-successor", "the privileged helper launches the replacement",
          ("ElevateSuccessor",), "OrdinarySuccessor"),
    _case("windows-force-too-soon", "force enabled before the Windows restart wait expires",
          ("EarlyForce",), "ForceRequiresConsent"),
    _case("windows-force-automatic", "timeout forces a stalled Windows exit without user consent",
          ("AutoForce",), "ForceRequiresConsent"),
    _case("windows-late-stop-access", "Windows cannot stop the old engine after it has frozen work",
          ("LateStopAccess",), "StopDenialPreservesService"),
    _case("windows-exited-handle", "a retained process handle causes Windows to abandon a checkpoint after handoff",
          ("OpenHandleMeansAlive",), "CheckpointHasOwner"),
    _case("pre-f341e05", "historical, before f341e05: the window opened before holding presence "
          "and idle exit acted on an earlier sample",
          ("PresenceAfterWindow", "IdleCommitNonAtomic"), "WindowHasEngine"),
    _case("hold-without-atomic-idle", "historical part of f341e05: holding presence first is not "
          "enough while idle exit acts on an earlier sample",
          ("IdleCommitNonAtomic",), "WindowHasEngine"),
    _case("window-before-presence", "historical part of f341e05: an atomic idle commit is not "
          "enough while the window opens before holding presence",
          ("PresenceAfterWindow",), "WindowHasEngine"),
    # Design hazards: guards the current code has, each removed in turn.
    _case("stop-races-restore", "guard added with d77e8d4: restoreMu serializes Stop with one "
          "conversation's restoration once the replacement serves before restoring",
          ("StopRacesRestore",), "StopIsFinal"),
    _case("finish-ungated", "guard from 5d7b305: handoff waits for a normal finalization "
          "(lockFinish)", ("FinishUngated",), "WorkHasLiveOwner"),
    _case("summary-uses-write-budget", "observed blocked tools leave too little of the request budget for final persistence",
          ("SummaryUsesWriteBudget",), "SummaryLeavesWriteBudget"),
    _case("parked-not-checkpointed", "guard from 5d7b305: the checkpoint covers parked registries",
          ("ParkedNotCheckpointed",), "WorkHasLiveOwner"),
    _case("skip-parked-index-entry", "a completed manager must leave the parked checkpoint indexed",
          ("SkipParkedIndexEntry",), "ReadyHasNoPendingCheckpoint"),
    _case("idle-counts-only-managers", "guard required by f341e05: idle load includes parked "
          "workers, restoration and handoff (Engine.ActiveWork)",
          ("IdleCountsOnlyManagers",), "WorkHasLiveOwner"),
    _case("parked-successor-detached", "seeded split choose/take then occupy: retained workers "
          "temporarily disappear from the runtime before successor admission",
          ("ParkedAdmissionNonAtomic",), "RegistryAlwaysAccounted"),
    _case("parked-owner-checked-late", "same runtime accepts a successor from another project",
          ("ParkedOwnerCheckedLate",), "ParkedSuccessorOwnsProject"),
    # Witnesses: the scenarios behind the invariants are reachable.
    _case("reach-restored-window", "witness", witness="NeverRestoredIntoWindow"),
    _case("reach-parked-checkpoint", "witness", witness="NeverParkedCheckpoint"),
    _case("reach-ready-without-recovery", "witness", witness="NeverReadyWithoutRecovery"),
    _case("reach-parked-successor", "witness", witness="NeverParkedSuccessor"),
    _case("reach-refused-parked-successor", "witness", witness="NeverRefusedParkedSuccessor"),
    _case("reach-refused-foreign-parked-successor", "witness", witness="NeverRefusedForeignParkedSuccessor"),
    _case("reach-stop-before-restore", "witness", witness="NeverStopBeforeRestore"),
    _case("reach-opened-after-deadline", "witness", witness="NeverOpenedAfterDeadline"),
    _case("reach-idle-exit-after-close", "witness", witness="NeverIdleExitAfterClose"),
    _case("reach-relaunch-after-idle-commit", "witness", witness="NeverRelaunchAfterIdleCommit"),
    _case("reach-finish-waits-for-handoff", "witness", witness="NeverFinishWaitsForHandoff"),
    _case("handoff-after-idle", "restart admits a handoff after idle exit commits", ("HandoffAfterIdle",), "IdleCommitClosesHandoff"),
    _case("idle-ignores-transfer", "an active data transfer loses its idle engine", ("IdleIgnoresTransfer",), "TransferKeepsEngine"),
    _case("reach-unheld-transfer", "witness", witness="NeverUnheldTransfer"),
    _case("reach-ack-with-unknown-tool", "witness", witness="NeverAckWithUnknownTool"),
    # C-037 refinement: a saved project read is not an owner claim.
    _case("project-move-current", "serialize Move with claim and explicit goal resume", model="project-move"),
    _case("project-move-stale-claim", "Move commits after tagged owner lookup, before Registry occupation",
          ("UnorderedClaim",), "ClaimOwnsProject", model="project-move"),
    _case("project-move-false-goal-resume", "Move commits after goal preflight, before its durable receipt",
          ("UnorderedGoal",), "ResumeReceiptOwnsProject", model="project-move"),
    _case("project-move-refusal-drops-parked", "foreign owner refusal discards the parked registry",
          ("RefusalDropsParked",), "RefusalKeepsParked", model="project-move"),
    *(_case(name, "witness", witness=witness, model="project-move") for name, witness in (
        ("project-move-reach-wake", "NeverWakeClaim"),
        ("project-move-reach-goal", "NeverGoalClaim"),
        ("project-move-reach-refusal", "NeverMoveBeforeRefusal"),
        ("project-move-reach-after-claim", "NeverMoveAfterClaim"),
    )),
    # C-003 event stream.
    _stream("stream-current", "current design: every switch off"),
    _stream("stream-v0.1.45-lost-marker", "historical, shipped through v0.1.45: the rewind marker was "
            "broadcast after recordMu with seq 0 and never stored, so a slow or reconnecting reader "
            "kept the truncated rows", ("MarkerUnstored", "MarkerAfterUnlock"), "ConvergedView"),
    _stream("stream-v0.1.45-seq-reuse", "historical, shipped through v0.1.45: with nothing stored at "
            "the cut, a restart reseeded the counter below seqs already issued",
            ("MarkerUnstored", "MarkerAfterUnlock"), "SeqIdentity"),
    _stream("stream-marker-unstored", "historical part of the v0.1.45 design: an unstored marker alone loses "
            "the cut for a slow reader", ("MarkerUnstored",), "ConvergedView"),
    _stream("stream-marker-unstored-reuse", "historical part of the v0.1.45 design: an unstored marker alone "
            "lets a restart reuse seqs", ("MarkerUnstored",), "SeqIdentity"),
    _stream("stream-marker-after-unlock", "historical part of the v0.1.45 design: a marker broadcast after "
            "recordMu races a concurrent row, which the reader then drops or erases",
            ("MarkerAfterUnlock",), "ConvergedView"),
    _stream("stream-marker-write-failure", "a refused marker write leaves the earlier truncation committed",
            ("CommitOnMarkerFailure",), "ConvergedView"),
    _stream("stream-cut-after-mode-change", "cutting for an obsolete replacement discards the original history",
            ("CutDespiteModeChange",), "StaleEditPreservesHistory"),
    _stream("stream-reach-restored-stale-edit", "reconnect after a refusal and a restart",
            witness="NeverRecoverAfterStaleEdit"),
    _stream("stream-retry-without-receipt", "a rejected retry receipt leaves a running turn",
            ("ReopenWithoutReceipt",), "RetryHasReceipt"),
    _stream("stream-reach-restarted-retry", "reconnect after retry admission", witness="NeverRestartedRetry"),
    _stream("stream-skipped-insert", "a zero-row SQL insert is announced with a durable event sequence",
            ("PublishSkippedInsert",), "ConvergedView"),
    _stream("stream-broadcast-after-unlock", "guard since cb0edb5: Engine.record broadcasts under "
            "recordMu, so stored and streamed order agree", ("BroadcastAfterUnlock",), "ConvergedView"),
    _stream("stream-drop-when-slow", "guard since cb0edb5: a stored row that does not fit a slow "
            "subscriber flags it lagged", ("DropWhenSlow",), "ConvergedView"),
    _stream("stream-reach-catch-up-across-rewind", "witness", witness="NeverCatchUpAcrossRewind"),
    _stream("stream-reach-record-after-restart", "witness", witness="NeverRecordAfterRestart"),
    _stream("stream-reach-rejected-rewind", "restart and reconnect after a refused marker write",
            witness="NeverRecoverAfterMarkerRefusal"),
    _stream("stream-reach-rejected-record", "another durable event reaches the reader after a write refusal",
            witness="NeverRecordAfterWriteRefusal"),
    # C-009 / C-012: human cancellation and manager arming authority.
    _scheduling("schedule-current", "required scheduling authorization protocol: every switch off"),
    _scheduling("schedule-pre-cancel-authority", "historical d0a6d83: human deletion cancelled one row without withdrawing waiting authority",
                ("CancelDoesNotRevoke",), "EveryArmAuthorized"),
    _scheduling("schedule-cancel-receipt-required", "guard: every first human cancellation records its authority",
                ("CancelDoesNotRevoke",), "CancellationIsDurable"),
    _scheduling("schedule-claimed-cancel-ignored", "guard found by this model: a claimed one-shot is done before its running check ends, but the first human cancellation must still revoke waiting",
                ("ClaimedCancelIgnored",), "ClaimedCancellationStopsReport"),
    _scheduling("schedule-manager-cancel-masks-human", "guard found by this model: a manager-cancelled row must not mask the first real human cancellation",
                ("ManagerCancelledMasksHuman",), "EveryArmAuthorized"),
    _scheduling("schedule-continue-grants", "guard: ordinary human continuation is unchanged, not permission",
                ("ContinueGrantsPermission",), "EveryArmAuthorized"),
    _scheduling("schedule-late-allow", "guard: classification completion cannot reorder original human decisions",
                ("LateAllowOverridesCancel",), "EveryArmAuthorized"),
    _scheduling("schedule-stale-policy-read", "guard: create, replacement and report rearm each recheck policy in their write transaction",
                ("CommitSkipsPolicyRecheck",), "EveryArmAuthorized"),
    _scheduling("schedule-restart-forgets", "guard: restart reads durable human authority independently of manager replay",
                ("RestartForgetsPolicy",), "EveryArmAuthorized"),
    _scheduling("schedule-compact-forgets", "guard: compaction does not replace durable human authority with its summary",
                ("CompactForgetsPolicy",), "EveryArmAuthorized"),
    _scheduling("schedule-split-cancellation", "guard: cancellation and the typed human receipt commit atomically",
                ("CancelReceiptNotAtomic",), "CancellationIsAtomic"),
    _scheduling("schedule-cancel-moved-target", "guard: the human cancellation's selected destination must still match at mutation",
                ("CancelDestinationUnchecked",), "CancellationKeepsSelectedTarget"),
    _scheduling("schedule-retarget-after-terminal", "guard found by this model: PATCH must revalidate editable status in its mutation transaction",
                ("RetargetIgnoresStatus",), "TerminalDestinationStable"),
    _scheduling("schedule-repeat-delete-revokes", "guard: repeating an old human DELETE cannot revoke a later explicit allowance",
                ("RepeatedDeleteRevokes",), "DuplicateDeleteKeepsLaterAllowance"),
    *(_scheduling(name, "witness", witness=witness) for name, witness in (
        ("schedule-reach-claimed-cancel", "NeverCancelClaimed"),
        ("schedule-reach-manager-then-human-cancel", "NeverCancelManagerCancelled"),
        ("schedule-reach-fresh-after-cancel-allow", "NeverFreshAfterCancellation"),
        ("schedule-reach-repeat-after-allow", "NeverRepeatAfterAllowance"),
        ("schedule-reach-denied-arm", "NeverRefuseDeniedArm"),
        ("schedule-reach-moved-cancel-refusal", "NeverRefuseMovedCancel"),
        ("schedule-reach-cancel-storage-refusal", "NeverRefuseCancelStorage"),
        ("schedule-reach-terminal-edit-refusal", "NeverRefuseTerminalEdit"),
        ("schedule-reach-claimed-edit-refusal", "NeverRefuseClaimedEdit"),
        ("schedule-reach-restart-compact", "NeverRetainAcrossRestartAndCompact"),
        ("schedule-reach-human-active-denied", "NeverHumanActiveWhileDenied"),
        ("schedule-reach-replace", "NeverReplace"),
        ("schedule-reach-report", "NeverReport"),
    )),
    # Orthogonal multi-event authority timeline; row lifecycle stays above.
    _consent("consent-current", "current source-ordered human consent protocol"),
    _consent("consent-pre-cancel-authority", "historical d0a6d83: human cancellation did not supply durable waiting authority",
             ("HumanCancelDoesNotWithdraw",), "EveryArmAuthorized"),
    _consent("consent-completion-order-arm", "seeded guard removal: classification return order replaces original input order",
             ("ClassificationCompletionOverridesSequence",), "EveryArmAuthorized"),
    _consent("consent-completion-order-policy", "seeded guard removal: settled policy must retain the latest original decisive source",
             ("ClassificationCompletionOverridesSequence",), "SettledPolicyMatchesLatestIntent"),
    _consent("consent-cancel-dedupe-arm", "seeded guard removal: another schedule ID inherits the conversation's old cancellation receipt",
             ("CancelDeduplicatesByThread",), "EveryArmAuthorized"),
    _consent("consent-cancel-dedupe-policy", "seeded guard removal: a second schedule ID must supply its own decisive human cancellation",
             ("CancelDeduplicatesByThread",), "SettledPolicyMatchesLatestIntent"),
    _consent("consent-duplicate-delete-policy", "seeded guard removal: replaying an old DELETE appends a new denial after later permission",
             ("DuplicateDeleteAppendsDeny",), "LaterAllowanceSurvivesDuplicate"),
    _consent("consent-duplicate-delete-receipt", "seeded guard removal: the exact old human cancellation must have one receipt",
             ("DuplicateDeleteAppendsDeny",), "ExactIDReceiptUniqueness"),
    _consent("consent-pending-arm", "seeded guard removal: unresolved human input cannot admit a manager mutation",
             ("PendingInputDoesNotBlock",), "EveryArmAuthorized"),
    *(_consent(name, "witness", witness=witness) for name, witness in (
        ("consent-reach-full-timeline", "NeverFullHumanTimeline"),
        ("consent-reach-out-of-order-classification", "NeverOutOfOrderClassification"),
        ("consent-reach-late-allow-retains-cancel", "NeverLateAllowPreservesCancellation"),
        ("consent-reach-two-reauthorizations", "NeverTwoRoundsOfReauthorization"),
        ("consent-reach-second-id-cancel", "NeverSecondIDRevokesLaterAllowance"),
        ("consent-reach-repeat-after-allow", "NeverDuplicatePreservesLaterAllowance"),
        ("consent-reach-pending-refusal", "NeverPendingRefusal"),
        ("consent-reach-storage-refusal", "NeverStorageRefusal"),
        ("consent-reach-continue-retains-deny", "NeverOrdinaryContinuePreservesDenial"),
        ("consent-reach-second-allow-survives-late-result", "NeverSecondAllowSurvivesEarlierResult"),
    )),
    _case("wake-backfill-current", "per-call budget and a fresh write-time policy check", model="wake-backfill"),
    _case("wake-backfill-pre-fix", "observed same-turn retry makes no progress after its first batch",
          ("PerTurnBudget",), "PendingBackfillAdvances", model="wake-backfill"),
    _case("wake-backfill-stale-write", "seeded write ignores a new human instruction after verification",
          ("SkipWritePolicyRecheck",), "EveryArmAuthorized", model="wake-backfill"),
    *(_case("wake-backfill-reach-" + name, "same-turn backfill reachability", witness=witness, model="wake-backfill")
      for name, witness in (
          ("pending", "NeverBatchPending"),
          ("arm", "NeverSameTurnArm"),
          ("late-input", "NeverWritePending"),
          ("denial", "NeverDenialSettles"),
      )),
)


def render_config(case: Case) -> str:
    model = MODELS[case.model]
    progress = model.properties and not case.switches and case.expected() is None
    lines = ["SPECIFICATION " + (model.progress_spec if progress else "Spec"), "CONSTANTS"]
    for name in model.switches:
        lines.append(f"  {name} = {'TRUE' if name in case.switches else 'FALSE'}")
    for name, value in model.constants:
        lines.append(f"  {name} = {value}")
    lines.append("INVARIANTS " + " ".join(case.invariants()))
    if progress:
        lines.append("PROPERTIES " + " ".join(model.properties))
    return "\n".join(lines) + "\n"


_admission_model, _admission_cases = provider_admission_cases(ROOT, Model, _case)
MODELS[_admission_model.name] = _admission_model
CASES += _admission_cases

@dataclass(frozen=True)
class Outcome:
    passed: bool  # TLC finished without finding an error
    violated: str | None  # invariant TLC reported, if any
    distinct: int | None  # distinct states found
    error: str | None  # anything TLC reported that is neither


_VIOLATED = re.compile(r"^Error: Invariant (\w+) is violated\.", re.M)
_DISTINCT = re.compile(r"([\d,]+) distinct states found")


def parse_output(text: str) -> Outcome:
    violated = _VIOLATED.search(text)
    # Progress lines may use grouped numbers and precede the final total.
    # The completed exploration, not its first progress sample, is evidence.
    counts = _DISTINCT.findall(text)
    passed = "Model checking completed. No error has been found." in text
    error = None
    if not passed and not violated:
        error = next((ln for ln in text.splitlines() if ln.startswith("Error:")), "TLC did not finish")
    return Outcome(passed, violated.group(1) if violated else None,
                   int(counts[-1].replace(",", "")) if counts else None, error)


def judge(case: Case, outcome: Outcome) -> str | None:
    """Returns why the outcome is not the expected one, or None."""
    if outcome.error:
        return outcome.error
    want = case.expected()
    if want is None:
        return None if outcome.passed else f"expected no violation, TLC reported {outcome.violated}"
    if outcome.violated == want:
        return None
    if outcome.passed:
        return f"expected {want} to be violated, TLC found no error"
    return f"expected {want} to be violated, TLC reported {outcome.violated}"


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def find_jar(explicit: str | None, fetch: bool) -> Path:
    for candidate in (explicit, os.environ.get("TLA2TOOLS_JAR")):
        if candidate:
            path = Path(candidate).expanduser()
            if not path.is_file():
                raise SystemExit(f"tla2tools.jar not found at {path}")
            return path
    if not CACHE_JAR.is_file():
        if not fetch:
            raise SystemExit(f"tla2tools.jar not found; pass --fetch to download {TLA_VERSION} "
                             f"into {CACHE_JAR}, or set TLA2TOOLS_JAR")
        CACHE_JAR.parent.mkdir(parents=True, exist_ok=True)
        partial = CACHE_JAR.with_suffix(".part")
        with urllib.request.urlopen(TLA_URL, timeout=120) as resp, partial.open("wb") as out:
            shutil.copyfileobj(resp, out)
        if sha256(partial) != TLA_SHA256:
            partial.unlink()
            raise SystemExit(f"downloaded tla2tools.jar does not match the pinned SHA-256 {TLA_SHA256}")
        partial.replace(CACHE_JAR)
    elif sha256(CACHE_JAR) != TLA_SHA256:
        raise SystemExit(f"{CACHE_JAR} does not match the pinned SHA-256 {TLA_SHA256}")
    return CACHE_JAR


def write_private_text(path: Path, text: str) -> None:
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as stream:
        stream.write(text)


def captured_text(value: str | bytes | None) -> str:
    return value.decode("utf-8", errors="replace") if isinstance(value, bytes) else value or ""


def run_case(case: Case, jar: Path, out: Path, timeout: int = 600, *, parallel: bool = False) -> tuple[Outcome, Path]:
    # TLC resolves the config beside the module, so each case gets a copy.
    spec = MODELS[case.model].spec
    workdir = out.absolute() / case.name
    workdir.mkdir(parents=True)
    # SANY extracts standard modules into java.io.tmpdir. Concurrent JVMs
    # must not read another check's partially written Naturals/Sequences files.
    java_tmp = workdir.resolve() / "java-tmp"
    java_tmp.mkdir()
    shutil.copy(spec, workdir / spec.name)
    write_private_text(workdir / "case.cfg", render_config(case))
    # Limit both TLC's automatic worker count and JVM service threads when
    # sharing a host. The serial path keeps the original Java defaults.
    cpu_limit = ["-XX:ActiveProcessorCount=2"] if parallel else []
    failure = None
    try:
        proc = subprocess.run(
            ["java", *cpu_limit, "-Djava.io.tmpdir=" + str(java_tmp), "-XX:+UseParallelGC", "-cp", str(jar.absolute()), "tlc2.TLC", "-deadlock", "-workers", "auto",
             "-metadir", str(workdir / "states"), "-config", "case.cfg", spec.name],
            cwd=workdir, capture_output=True, text=True, timeout=timeout,
        )
        output = proc.stdout + proc.stderr
        if proc.returncode != 0 and "Model checking completed. No error has been found." in output:
            failure = f"Error: TLC exited with status {proc.returncode} after reporting completion."
        elif _VIOLATED.search(output) and proc.returncode != 12:
            failure = f"Error: expected TLC invariant violation status 12, got status {proc.returncode}."
    except subprocess.TimeoutExpired as exc:
        # TimeoutExpired may contain bytes even with text=True. Save complete
        # original streams before reporting failure; a partial proof is not a pass.
        output = captured_text(exc.stdout) + captured_text(exc.stderr)
        failure = f"Error: TLC timed out after {timeout}s."
    if failure:
        output += "\n" + failure + "\n"
    log = workdir / "tlc.out"
    write_private_text(log, output)
    shutil.rmtree(workdir / "states", ignore_errors=True)
    outcome = parse_output(output)
    if failure:
        outcome = Outcome(False, outcome.violated, outcome.distinct, failure)
    return outcome, log


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("cases", nargs="*", help="case names (default: all)")
    ap.add_argument("--jobs", type=int, choices=(1, 2), default=2 if (os.cpu_count() or 1) >= 4 else 1,
                    help="maximum simultaneous TLC cases (default two on hosts with at least four CPUs)")
    ap.add_argument("--jar", help="path to tla2tools.jar")
    ap.add_argument("--fetch", action="store_true", help=f"download TLC {TLA_VERSION} if missing")
    ap.add_argument("--out", help="directory for per-case configs and TLC output")
    ap.add_argument("--list", action="store_true", help="list cases and exit")
    args = ap.parse_args(argv)

    by_name = {c.name: c for c in CASES}
    if args.list:
        for c in CASES:
            print(f"{c.name:38} {c.model:9} expect {c.expected() or 'pass':26} {c.source}")
        return 0
    unknown = [n for n in args.cases if n not in by_name]
    if unknown:
        ap.error(f"unknown case: {', '.join(unknown)}")
    selected = [by_name[n] for n in args.cases] or list(CASES)

    if len({case.name for case in selected}) != len(selected):
        ap.error("duplicate case names would share an output directory")
    jar = find_jar(args.jar, args.fetch)
    out = Path(args.out) if args.out else Path(tempfile.mkdtemp(prefix="zwai-model-check-"))
    out.mkdir(parents=True, exist_ok=True)

    jobs = min(args.jobs, len(selected))

    def execute(case):
        return run_case(case, jar, out, parallel=jobs > 1)

    if jobs == 1:
        return report(selected, map(execute, selected), out)
    pool = ThreadPoolExecutor(max_workers=jobs)
    try:
        # map reports in registry order even when the second JVM finishes first.
        return report(selected, pool.map(execute, selected), out)
    finally:
        pool.shutdown(wait=True, cancel_futures=True)


def report(selected, results, out):
    failures = 0
    for case, (outcome, log) in zip(selected, results, strict=True):
        problem = judge(case, outcome)
        result = "pass" if outcome.passed else f"violates {outcome.violated}"
        states = f"{outcome.distinct} states" if outcome.distinct is not None else "-"
        print(f"{'ok  ' if problem is None else 'FAIL'} {case.name:38} {result:30} {states}", flush=True)
        if problem:
            failures += 1
            print(f"     {problem}; see {log}")
    print(f"{len(selected) - failures}/{len(selected)} cases as expected; output in {out}")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())

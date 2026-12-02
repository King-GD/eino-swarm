--------------------------- MODULE GatewayCompletion -------------------------
EXTENDS Naturals, Sequences

CONSTANTS DropSnapshotAfterAnyDelta, OverwriteConflict
VARIABLES streamed, snapshot, visible, complete

Channels == {"answer", "reasoning"}
Values == {<<>>, <<"a">>, <<"a", "b">>, <<"b">>}
vars == <<streamed, snapshot, visible, complete>>

Prefix(first, second) ==
    Len(first) <= Len(second) /\ first = SubSeq(second, 1, Len(first))

Init ==
    /\ streamed \in [Channels -> Values]
    /\ snapshot \in [Channels -> Values]
    /\ visible = streamed
    /\ complete = FALSE

Complete ==
    /\ ~complete
    /\ complete' = TRUE
    /\ visible' = [channel \in Channels |->
        IF DropSnapshotAfterAnyDelta /\ (\E c \in Channels : streamed[c] # <<>>)
        THEN streamed[channel]
        ELSE IF Prefix(streamed[channel], snapshot[channel])
                \/ (OverwriteConflict /\ snapshot[channel] # <<>>)
             THEN snapshot[channel] ELSE streamed[channel]]
    /\ UNCHANGED <<streamed, snapshot>>

Next == Complete \/ (complete /\ UNCHANGED vars)
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ streamed \in [Channels -> Values]
    /\ snapshot \in [Channels -> Values]
    /\ visible \in [Channels -> Values]
    /\ complete \in BOOLEAN

CompatibleSnapshotIsComplete ==
    complete => \A c \in Channels : Prefix(streamed[c], snapshot[c]) => visible[c] = snapshot[c]
AlreadyVisibleIsPreserved ==
    complete => \A c \in Channels : Prefix(streamed[c], visible[c])

NeverTerminalOnlyAnswer ==
    ~(complete /\ streamed["reasoning"] # <<>> /\ streamed["answer"] = <<>>
               /\ visible["answer"] # <<>>)
NeverAnswerSuffix ==
    ~(complete /\ streamed["answer"] # <<>> /\ Len(visible["answer"]) > Len(streamed["answer"]))
NeverConflictIgnored ==
    ~(complete /\ ~Prefix(streamed["answer"], snapshot["answer"])
               /\ snapshot["answer"] # <<>> /\ visible["answer"] = streamed["answer"])
=============================================================================

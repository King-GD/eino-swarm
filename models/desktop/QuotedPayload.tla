--------------------------- MODULE QuotedPayload ---------------------------
EXTENDS Naturals, Sequences
CONSTANTS ScanInside, CollapseEscape, AcceptPartial, NoteBeforeQuote
VARIABLES state
vars == <<state>>

(* Each block holds a literal of the other role and a closing delimiter
   with zero to two existing spaces. An optional plain prefix invalidates
   the envelope. The reader also sees old, unescaped cross-role literals. *)
Init == state \in {[phase |-> "encode", spaces |-> count, encoded |-> 0,
                  prefix |-> plain, legacy |-> old, request |-> body,
                  note |-> comment, parsed |-> <<>>, restored |-> 0] :
                  count \in 0..2, plain \in BOOLEAN, old \in BOOLEAN,
                  body \in BOOLEAN, comment \in BOOLEAN}
Encode == /\ state.phase = "encode"
          /\ state' = [state EXCEPT !.phase = "read",
                       !.encoded = IF CollapseEscape /\ state.spaces = 1 THEN 1 ELSE state.spaces + 1]
QuotedBlocks == IF state.note THEN <<"quote", "note">> ELSE <<"quote">>
Outer == IF state.request THEN Append(QuotedBlocks, "request") ELSE QuotedBlocks
Read == /\ state.phase = "read"
        /\ state' = [state EXCEPT !.phase = "done", !.restored = state.encoded - 1,
                     !.parsed = IF state.prefix /\ ~AcceptPartial THEN <<>>
                                ELSE IF state.legacy /\ ScanInside THEN Append(Outer, "nested")
                                ELSE IF state.note /\ NoteBeforeQuote
                                     THEN IF state.request THEN <<"note", "quote", "request">> ELSE <<"note", "quote">>
                                ELSE Outer]
Spec == Init /\ [][Encode \/ Read]_vars
TypeOK == /\ state.phase \in {"encode", "read", "done"}
          /\ state.spaces \in 0..2 /\ state.encoded \in 0..3 /\ state.restored \in 0..2
          /\ state.prefix \in BOOLEAN /\ state.legacy \in BOOLEAN /\ state.request \in BOOLEAN
          /\ state.note \in BOOLEAN
          /\ state.parsed \in Seq({"quote", "note", "request", "nested"})
OnlyOuter == state.phase = "done" /\ ~state.prefix => state.parsed = Outer
LiteralIntact == state.phase = "done" /\ ~state.prefix => state.restored = state.spaces
PlainIntact == state.prefix => state.parsed = <<>>
NeverQuoted == ~(state.phase = "done" /\ state.parsed = <<"quote", "request">> /\ state.legacy)
NeverLiteral == ~(state.phase = "done" /\ state.parsed = <<"quote">> /\ state.restored = 2)
NeverPlain == ~(state.phase = "done" /\ state.prefix)
NoteFollowsQuote == state.phase = "done" /\ state.note /\ ~state.prefix /\ ~state.legacy
                  => state.parsed = Outer
=============================================================================

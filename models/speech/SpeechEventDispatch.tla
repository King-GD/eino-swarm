------------------------ MODULE SpeechEventDispatch ------------------------
EXTENDS Naturals, Sequences

CONSTANTS CheckOnlyOnRead, DelayFinalCR, CountSplitLF
VARIABLES wire, pos, skipLF, lines, delivered, phase, fresh
vars == <<wire, pos, skipLF, lines, delivered, phase, fresh>>

(* Two audio deltas and a completion. Each data line is followed by a blank
   line. The driver can split a read at any token or coalesce all events. *)
Endings == {<<"CR">>, <<"LF">>, <<"CR", "LF">>}
Event(ending) == <<"data">> \o ending \o ending
Init == /\ wire \in {Event(first) \o Event(second) \o Event(last) :
                    first \in Endings, second \in Endings, last \in Endings}
        /\ pos = 1 /\ lines = 0 /\ delivered = 0 /\ phase = "live"
        /\ fresh = TRUE /\ skipLF = FALSE

Cancel == /\ phase = "live" /\ delivered > 0 /\ pos <= Len(wire)
          /\ phase' = "cancelled"
          /\ UNCHANGED <<wire, pos, lines, delivered, fresh, skipLF>>

Consume ==
    /\ phase \in {"live", "cancelled"} /\ pos <= Len(wire)
    /\ LET token == wire[pos]
           refuse == phase = "cancelled" /\ (fresh \/ ~CheckOnlyOnRead)
           ignored == (token = "LF" /\ skipLF /\ ~(fresh /\ CountSplitLF))
                      \/ (token = "CR" /\ pos = Len(wire) /\ DelayFinalCR)
           advance == ~refuse /\ token # "data" /\ ~ignored
           emit == advance /\ lines % 2 = 1
       IN /\ lines' = IF advance THEN lines + 1 ELSE lines
          /\ delivered' = IF emit THEN delivered + 1 ELSE delivered
          /\ phase' = CASE refuse -> "aborted"
                         [] emit /\ phase = "cancelled" -> "late"
                         [] emit /\ delivered = 2 -> "done"
                         [] OTHER -> phase
          /\ skipLF' = (token = "CR")
    /\ pos' = pos + 1 /\ IF phase = "cancelled" THEN fresh' = fresh ELSE fresh' \in BOOLEAN
    /\ UNCHANGED wire

Spec == Init /\ [][Consume \/ Cancel]_vars
TypeOK == /\ pos \in 1..(Len(wire)+1) /\ delivered \in 0..3 /\ lines \in 0..6
          /\ phase \in {"live", "cancelled", "aborted", "late", "done"}
          /\ fresh \in BOOLEAN /\ skipLF \in BOOLEAN
NoLateDispatch == phase # "late"
CompleteAtEnd == pos > Len(wire) => phase # "live"
NoPrematureDone == phase = "done" => pos > Len(wire) \/
                   (pos = Len(wire) /\ skipLF /\ wire[pos] = "LF")
NeverCoalescedAbort == ~(phase = "aborted" /\ delivered = 1 /\ ~fresh)
NeverFinalCR == ~(phase = "done" /\ pos > Len(wire) /\ skipLF)
=============================================================================

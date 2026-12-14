------------------------- MODULE ComposerFocus ---------------------------
EXTENDS Naturals
(* Simplified visual viewport. Layout bottom is 8. Native scroll is included
   in pageTop and must be removed before comparing to the layout frame. *)
CONSTANTS MainOnly, DoublePan, LockZoom, ReleaseForeign, KeepOutside,
          DropOnBlur, FocusMain, OpenCancelled
VARIABLES phase, editor, pan, scroll, zoom, height, expanded, action, focus
vars == <<phase,editor,pan,scroll,zoom,height,expanded,action,focus>>
Init == /\ phase = "compact" /\ editor \in {"main","quote"} /\ focus = "none"
        /\ expanded = FALSE
        /\ pan \in 0..1 /\ scroll \in 0..1 /\ zoom \in BOOLEAN /\ height \in {4,7}
        /\ action = "none"
Edit == /\ phase = "compact" /\ phase' = "typing" /\ focus' = editor
        /\ expanded' = (editor = "main" \/ ~MainOnly)
        /\ UNCHANGED <<editor,pan,scroll,zoom,height,action>>
Press == /\ phase = "typing" /\ phase' = "blurred" /\ focus' = "none"
         /\ expanded' = (expanded /\ ~DropOnBlur)
         /\ UNCHANGED <<editor,pan,scroll,zoom,height,action>>
OtherPointer == /\ phase = "blurred" /\ phase' = "other"
                /\ expanded' = (expanded /\ ~ReleaseForeign)
                /\ UNCHANGED <<editor,pan,scroll,zoom,height,action,focus>>
Release == /\ phase \in {"blurred","other"} /\ phase' = "released"
           /\ action' \in {"click","cancel","outside"}
           /\ expanded' = (expanded /\ (action' = "click" \/ (action' = "outside" /\ KeepOutside)))
           /\ UNCHANGED <<editor,pan,scroll,zoom,height,focus>>
Click == /\ phase = "released"
         /\ phase' = IF (action = "click" /\ expanded) \/ (action # "click" /\ OpenCancelled)
                    THEN "picker" ELSE "idle"
         /\ UNCHANGED <<editor,pan,scroll,zoom,height,action,focus,expanded>>
Close == /\ phase = "picker" /\ phase' = "restored"
         /\ focus' = IF FocusMain THEN "main" ELSE editor
         /\ UNCHANGED <<editor,pan,scroll,zoom,height,action,expanded>>
Spec == Init /\ [][Edit \/ Press \/ OtherPointer \/ Release \/ Click \/ Close
                   \/ (phase \in {"idle","restored"} /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"compact","typing","blurred","other","released","picker","idle","restored"}
          /\ editor \in {"main","quote"} /\ focus \in {"main","quote","none"}
          /\ pan \in 0..1 /\ scroll \in 0..1 /\ height \in {4,7}
          /\ {zoom,expanded} \subseteq BOOLEAN /\ action \in {"none","click","cancel","outside"}
VisibleBottom == pan + height
MeasuredBottom == VisibleBottom + (IF DoublePan THEN scroll ELSE 0)
Inset == IF phase \in {"typing","restored"} /\ expanded /\ (~zoom \/ LockZoom) /\ MeasuredBottom < 8 THEN 8 - MeasuredBottom ELSE 0
Reachable == phase \in {"typing","restored"} /\ ~zoom => 8 - Inset <= VisibleBottom
UserZoom == zoom => Inset = 0
Trigger == phase \in {"blurred","other"} /\ editor = "main" => expanded
Discard == phase = "released" /\ action # "click" => ~expanded
NoOpen == phase = "picker" => action = "click"
ReturnToEditor == phase = "restored" => focus = editor
NeverQuote == ~(phase = "restored" /\ focus = "quote" /\ scroll = 1 /\ ~zoom)
NeverCancelled == ~(phase = "idle" /\ action = "cancel")
NeverOutside == ~(phase = "idle" /\ action = "outside")
========================================================================

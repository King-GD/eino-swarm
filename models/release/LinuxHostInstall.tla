---------------------------- MODULE LinuxHostInstall ----------------------------

(* The old engine owns shared launch admission for its lifetime. The
   installer enables the independent boot service before asking for a
   checkpoint. After exit it claims exclusive launch admission and checks
   again for a standalone owner. An intervening launcher may win safely. *)
CONSTANTS EnableWithoutConsent, RetireWithoutBoot, SkipIdleRecheck
VARIABLES confirmed, enabled, saved, retired, standalone, managed, supervised, powered

vars == <<confirmed, enabled, saved, retired, standalone, managed, supervised, powered>>

Init ==
    /\ confirmed = FALSE /\ enabled = FALSE /\ saved = FALSE /\ retired = FALSE
    /\ standalone = TRUE /\ managed = FALSE /\ supervised = FALSE /\ powered = TRUE

TypeOK == \A value \in {confirmed, enabled, saved, retired, standalone, managed, supervised, powered}:
              value \in BOOLEAN

Confirm ==
    /\ powered /\ ~confirmed /\ confirmed' = TRUE
    /\ UNCHANGED <<enabled, saved, retired, standalone, managed, supervised, powered>>

Enable ==
    /\ powered /\ ~enabled /\ (confirmed \/ EnableWithoutConsent) /\ enabled' = TRUE
    /\ UNCHANGED <<confirmed, saved, retired, standalone, managed, supervised, powered>>

Checkpoint ==
    /\ powered /\ standalone /\ ~saved /\ (enabled \/ RetireWithoutBoot) /\ saved' = TRUE
    /\ UNCHANGED <<confirmed, enabled, retired, standalone, managed, supervised, powered>>

Retire ==
    /\ powered /\ standalone /\ saved /\ (enabled \/ RetireWithoutBoot)
    /\ retired' = TRUE /\ standalone' = FALSE
    /\ UNCHANGED <<confirmed, enabled, saved, managed, supervised, powered>>

CompetingLaunch ==
    /\ powered /\ ~standalone /\ ~managed
    /\ standalone' = TRUE /\ saved' = FALSE
    /\ UNCHANGED <<confirmed, enabled, retired, managed, supervised, powered>>

Claim ==
    /\ powered /\ enabled /\ ~managed /\ (~standalone \/ SkipIdleRecheck) /\ managed' = TRUE
    /\ UNCHANGED <<confirmed, enabled, saved, retired, standalone, supervised, powered>>

Start ==
    /\ powered /\ managed /\ ~supervised /\ supervised' = TRUE
    /\ UNCHANGED <<confirmed, enabled, saved, retired, standalone, managed, powered>>

PowerLoss ==
    /\ powered /\ powered' = FALSE /\ standalone' = FALSE /\ supervised' = FALSE
    /\ UNCHANGED <<confirmed, enabled, saved, retired, managed>>

Boot ==
    /\ ~powered /\ enabled /\ powered' = TRUE /\ managed' = TRUE /\ supervised' = TRUE
    /\ UNCHANGED <<confirmed, enabled, saved, retired, standalone>>

Next == Confirm \/ Enable \/ Checkpoint \/ Retire \/ CompetingLaunch \/ Claim \/ Start \/ PowerLoss \/ Boot
Spec == Init /\ [][Next]_vars

ConsentBeforeEnable == enabled => confirmed
BootBeforeRetire == retired => enabled
SingleOwner == ~(standalone /\ supervised)
NeverAdopted == ~(supervised /\ retired)
NeverBootedBeforeExplicitRetire == ~(supervised /\ ~retired)

=============================================================================

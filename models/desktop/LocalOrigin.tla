-------------------------- MODULE LocalOrigin -----------------------------
(* Browser writes and terminal upgrades share an origin decision. A raw
   client without an Origin follows the operation's own compatibility rule.
   Launch hooks are separately gated by shell mode and the bind address. *)
CONSTANTS EmptyHostLocal, IgnoreMode, DesktopOverride, FirstOnly, HostOnly,
          IgnoreScheme, MatchForeign, RemoteUpgrade, BlockLocal, PreferConfig
VARIABLES mode, bind, operation, peer, origin, allowed, launcher, phase
vars == <<mode,bind,operation,peer,origin,allowed,launcher,phase>>
Bindings == {"default","local","emptyHost","external","inheritedExternal"}
Origins == {"none","local","other","malformed","multiple","wrongScheme","nonLocal"}
Init == /\ mode \in {"desktop","engine","web"} /\ bind \in Bindings
        /\ operation \in {"mutation","terminal"} /\ peer \in {"local","remote"}
        /\ origin \in Origins /\ allowed = FALSE /\ launcher = FALSE /\ phase = "start"
Local == bind \in {"default","local"}
Launch == /\ phase = "start" /\ phase' = "ready"
          /\ launcher' = (((mode # "web" \/ IgnoreMode) /\ (Local \/ (EmptyHostLocal /\ bind = "emptyHost")
                             \/ (PreferConfig /\ bind = "inheritedExternal")))
                           \/ (mode = "desktop" /\ DesktopOverride))
          /\ UNCHANGED <<mode,bind,operation,peer,origin,allowed>>
Admit == /\ phase = "ready" /\ phase' = "checked"
         /\ allowed' = CASE origin = "none" -> operation = "mutation" \/ peer = "local" \/ RemoteUpgrade
                         [] origin = "multiple" -> FirstOnly
                         [] origin = "malformed" -> HostOnly
                         [] origin = "wrongScheme" -> IgnoreScheme
                         [] origin = "nonLocal" -> MatchForeign
                         [] OTHER -> origin = "local" /\ ~BlockLocal
         /\ UNCHANGED <<mode,bind,operation,peer,origin,launcher>>
Spec == Init /\ [][Launch \/ Admit \/ (phase = "checked" /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"start","ready","checked"} /\ mode \in {"desktop","engine","web"}
          /\ bind \in Bindings /\ origin \in Origins /\ operation \in {"mutation","terminal"}
          /\ peer \in {"local","remote"} /\ {launcher,allowed} \subseteq BOOLEAN
PrivateBind == launcher => Local
Shell == launcher => mode # "web"
ExactOrigin == allowed => origin \in {"none","local"}
RawTerminal == allowed /\ operation = "terminal" /\ origin = "none" => peer = "local"
Working == phase = "checked" /\ origin = "local" => allowed
NeverLocal == ~(allowed /\ launcher /\ bind = "default" /\ origin = "local")
NeverExplicit == ~(allowed /\ bind = "emptyHost" /\ ~launcher /\ origin = "none" /\ operation = "mutation")
NeverUpgrade == ~(allowed /\ operation = "terminal" /\ peer = "local" /\ origin = "none")
============================================================================

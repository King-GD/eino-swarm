-------------------------- MODULE VisionLabels ---------------------------
CONSTANTS DropGeneric, ForcePNG, TrustSuffix, Reclassify
Labels == {"image", "empty", "binary", "uti", "document"}
Formats == {"png", "jpeg", "other"}
Clients == {"paired", "direct", "web"}
VARIABLES client, label, suffix, declared, phase, sent, replay
vars == <<client, label, suffix, declared, phase, sent, replay>>
Init == /\ client \in Clients /\ label \in Labels /\ suffix \in Formats
        /\ declared \in {"png", "jpeg"} /\ phase = "pick"
        /\ sent = "none" /\ replay = "none"
Normalize ==
  CASE label = "image" -> declared
    [] suffix = "other" -> "file"
    [] label = "document" -> IF TrustSuffix THEN suffix ELSE "file"
    [] label \in {"binary", "uti"} /\ DropGeneric /\ client # "web" -> "file"
    [] OTHER -> IF client = "direct" /\ ForcePNG THEN "png" ELSE suffix
Send == /\ phase = "pick" /\ phase' = "sent" /\ sent' = Normalize
        /\ UNCHANGED <<client, label, suffix, declared, replay>>
Kind == IF sent = "file" THEN "file" ELSE "image"
Reload == /\ phase = "sent" /\ phase' = "loaded"
          /\ replay' = IF Reclassify THEN "file" ELSE Kind
          /\ UNCHANGED <<client, label, suffix, declared, sent>>
Spec == Init /\ [][Send \/ Reload \/ (phase = "loaded" /\ UNCHANGED vars)]_vars
TypeOK == /\ client \in Clients /\ label \in Labels /\ suffix \in Formats
          /\ phase \in {"pick","sent","loaded"} /\ sent \in {"none","file","png","jpeg"}
          /\ replay \in {"none","file","image"}
Explicit == phase # "pick" => (label = "document" => sent = "file") /\ (label = "image" => sent = declared)
Inferred == phase # "pick" /\ label \in {"empty","binary","uti"} =>
            sent = (IF suffix = "other" THEN "file" ELSE suffix)
Stable == phase = "loaded" => replay = Kind
NeverDirect == ~(phase = "loaded" /\ client = "direct" /\ label = "uti" /\ sent = "jpeg" /\ replay = "image")
NeverPaired == ~(phase = "sent" /\ client = "paired" /\ label = "document" /\ suffix = "png")
===========================================================================

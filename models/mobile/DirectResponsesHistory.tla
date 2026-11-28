----------------------- MODULE DirectResponsesHistory -----------------------
EXTENDS Naturals, Sequences

(* F-230 / C-013: the phone serializes its own transcript as Responses input.
   FirstSend and FollowUp cover first and second requests. The previous reply
   may already have been loaded from storage. Symbolic parts distinguish two
   texts, an empty text, an image and a file. The model keeps part order and
   identity, abstracting how plain text is joined and how bytes are encoded. *)

CONSTANTS
    ReplayOutputText,
    DropAssistantHistory

VARIABLES history, input

vars == <<history, input>>
Roles == {"user", "assistant"}
Text == {"textA", "textB", "empty"}
Parts == Text \cup {"image", "file"}
PartLists == UNION {[1..n -> Parts] : n \in 1..2}

Turn(role, parts) == [role |-> role, parts |-> parts]
First == Turn("user", <<"textA">>)
Range(seq) == {seq[i] : i \in DOMAIN seq}
NonEmpty(parts) == SelectSeq(parts, LAMBDA p : p # "empty")
HasAttachment(turn) == \E p \in Range(turn.parts) : p \notin Text

PartType(part, outputText) ==
    CASE part = "image" -> "input_image"
      [] part = "file" -> "input_file"
      [] outputText -> "output_text"
      [] OTHER -> "input_text"

Encode(turn) ==
    LET parts == NonEmpty(turn.parts)
        outputText == ReplayOutputText /\ turn.role = "assistant"
        plain == turn.role = "assistant" /\ ~HasAttachment(turn) /\ ~outputText
        values == IF ~plain /\ parts = <<>> THEN <<"empty">> ELSE parts
    IN [role |-> turn.role,
        content |-> IF plain THEN "string" ELSE "parts",
        parts |-> [i \in DOMAIN values |->
            [kind |-> IF plain THEN "plain" ELSE PartType(values[i], outputText),
             value |-> values[i]]]]

Init == /\ history = <<>>
        /\ input = <<>>

Send(turns) ==
    /\ history' = turns
    /\ LET kept == IF DropAssistantHistory
                    THEN SelectSeq(turns, LAMBDA turn : turn.role # "assistant")
                    ELSE turns
       IN input' = [i \in DOMAIN kept |-> Encode(kept[i])]

FirstSend == /\ history = <<>>
             /\ Send(<<First>>)

FollowUp ==
    /\ history = <<First>>
    /\ \E reply, user \in PartLists :
        Send(<<First, Turn("assistant", reply), Turn("user", user)>>)

Spec == Init /\ [][FirstSend \/ FollowUp]_vars

TypeOK ==
    /\ Len(history) \in {0, 1, 3}
    /\ Len(input) \in 0..3
    /\ \A t \in Range(history) : t.role \in Roles /\ t.parts \in PartLists
    /\ \A m \in Range(input) :
        /\ m.role \in Roles
        /\ m.content \in {"string", "parts"}
        /\ \A p \in Range(m.parts) : p.value \in Parts

RequestsUseInputTypes ==
    \A m \in Range(input) :
        /\ ((m.content = "string") <=>
            (m.role = "assistant" /\ \A p \in Range(m.parts) : p.value \in Text))
        /\ \A p \in Range(m.parts) :
            IF m.content = "string" THEN p.kind = "plain"
            ELSE CASE p.value \in Text -> p.kind = "input_text"
                   [] p.value = "image" -> p.kind = "input_image"
                   [] p.value = "file" -> p.kind = "input_file"

HistoryPreserved ==
    /\ DOMAIN input = DOMAIN history
    /\ \A i \in DOMAIN history :
        /\ input[i].role = history[i].role
        /\ NonEmpty([j \in DOMAIN input[i].parts |-> input[i].parts[j].value])
           = NonEmpty(history[i].parts)

NeverTextFollowUp ==
    ~(Len(input) = 3 /\ input[2].role = "assistant" /\
      input[2].content = "string" /\ Len(input[2].parts) > 0)
NeverRichFollowUp ==
    ~(Len(input) = 3 /\ input[2].role = "assistant" /\
      \E p \in Range(input[2].parts) : p.kind \in {"input_image", "input_file"})

=============================================================================

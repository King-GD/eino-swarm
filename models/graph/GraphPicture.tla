--------------------------- MODULE GraphPicture ---------------------------
EXTENDS Naturals, FiniteSets

(* The picture receives one bounded snapshot. Its stored links can connect
   through a phrase or a subject outside the page. Only the links between
   suitable subjects in the page become edges. Disconnected groups remain
   visible using just those subjects and edges. *)
CONSTANTS DropPhraseNeighbor, DrawPhrase, AddScope, InventFact

Reals == {"a", "b", "c", "d"}
Phrase == "phrase"
Scope == "scope"
Subjects == Reals \cup {Phrase}
CandidateLinks == {{"a", "b"}, {"b", "c"}, {"c", "d"},
                   {"a", Phrase}, {"b", Phrase}, {"c", Phrase}}

VARIABLES loaded, page, links

vars == <<loaded, page, links>>
Init == loaded = FALSE /\ page = {} /\ links = {}
Next ==
    /\ ~loaded
    /\ loaded' = TRUE
    /\ page' \in SUBSET Subjects
    /\ links' \in SUBSET CandidateLinks
Spec == Init /\ [][Next]_vars

Neighbors(s, edges) == UNION {e \in edges : s \in e} \ {s}
RealNodes == {s \in page \cap Reals :
    ~(DropPhraseNeighbor /\ Phrase \in Neighbors(s, links) /\
      Neighbors(s, links) \cap page \cap Reals = {})}
Nodes == RealNodes \cup (IF DrawPhrase THEN page \cap {Phrase} ELSE {})
StoredEdges == {e \in links : e \subseteq Nodes}
Facts == StoredEdges \cup
    (IF InventFact THEN {e \in CandidateLinks : e \subseteq Nodes} ELSE {})

RECURSIVE Reach(_, _, _)
Reach(s, edges, steps) ==
    IF steps = 0 THEN {s}
    ELSE LET previous == Reach(s, edges, steps - 1)
         IN previous \cup UNION {Neighbors(t, edges) : t \in previous}

Components == {Reach(s, Facts, Cardinality(Nodes)) : s \in Nodes}
(* Seed the previous synthetic links between disconnected groups. *)
ScopeEdges ==
    IF ~AddScope \/ Cardinality(Components) <= 1 THEN {}
    ELSE {{Scope, CHOOSE s \in component : TRUE} : component \in Components}
Drawn == Nodes \cup IF ScopeEdges = {} THEN {} ELSE {Scope}

TypeOK ==
    /\ loaded \in BOOLEAN
    /\ page \subseteq Subjects
    /\ links \subseteq CandidateLinks
PhraseHidden == Phrase \notin Drawn
RealSubjectsVisible == page \cap Reals \subseteq Drawn
FactsAreStored == Facts = StoredEdges
NoSyntheticScope == Scope \notin Drawn

NeverDrawsSole == ~(page = {"a"} /\ links = {} /\ Drawn = {"a"})
NeverDrawsPhraseNeighbor == ~(page = {"a", Phrase} /\ links = {{"a", Phrase}} /\ "a" \in Drawn)
NeverShowsSeparatePhraseNeighbors == ~(page = {"a", "b", Phrase} /\
    links = {{"a", Phrase}, {"b", Phrase}} /\ Drawn = {"a", "b"} /\ Facts = {})
NeverShowsSeparatePagedSubjects == ~(page = {"a", "c"} /\
    links = {{"a", "b"}, {"b", "c"}} /\ Drawn = {"a", "c"} /\ Facts = {})
NeverShowsSeparatePairs == ~(page = Reals /\
    links = {{"a", "b"}, {"c", "d"}} /\ Drawn = Reals /\ Facts = links)

=============================================================================

package config

// CompactTrigger is how many prompt tokens may sit on the next manager call
// before older replay is folded. A confirmed window uses
// goal_auto_compact_percent of that window, and stays under the ceiling by
// whichever is larger: compact_output_reserve, or the max_tokens this
// process actually sends. Endpoints reject input + requested output, not
// input alone. An unknown window (0) uses the fixed auto_compact_tokens
// budget: a context-length rejection later writes the real ceiling.
func (s SwarmConfig) CompactTrigger(window int) int {
	if window <= 0 {
		return s.AutoCompactLimit()
	}
	trigger := int(int64(window) * int64(s.GoalCompactPercent()) / 100)
	reserve := s.CompactOutputReserve()
	// The request asks for CompletionTokenLimit output tokens. A reserve
	// smaller than that still 400s: the endpoint counts the request, not
	// the tokens the model later emits.
	if n := s.CompletionTokenLimit(); n > reserve {
		reserve = n
	}
	if reserve > 0 && window > reserve {
		headroom := window - reserve
		if trigger <= 0 || headroom < trigger {
			trigger = headroom
		}
	}
	if trigger <= 0 {
		return 1
	}
	return trigger
}

// ScheduledCompactTrigger bounds unattended replay even when the advertised
// model window is large. A smaller window or larger output reserve still wins.
func (s SwarmConfig) ScheduledCompactTrigger(window int) int {
	return min(s.CompactTrigger(window), s.AutoCompactLimit())
}

// CompletionTokenLimit is how many tokens one chat completion may emit.
// Zero or negative falls back to the default so a hand-edit cannot
// omit the field and inherit whatever small cap the endpoint assumes.
func (s SwarmConfig) CompletionTokenLimit() int {
	if s.MaxCompletionTokens <= 0 {
		return DefaultMaxCompletionTokens
	}
	return s.MaxCompletionTokens
}

// CompactOutputReserve is how many tokens stay free under a confirmed window
// for the model's own completion. Zero or negative falls back to the default.
func (s SwarmConfig) CompactOutputReserve() int {
	if s.CompactOutputReserveTokens <= 0 {
		return DefaultCompactOutputReserveTokens
	}
	return s.CompactOutputReserveTokens
}

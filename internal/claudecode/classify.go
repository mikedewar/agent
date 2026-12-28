package claudecode

import "time"

// Classification is the arch §1 error classifier output.
type Classification struct {
	Kind    Class
	ResetAt time.Time // only set when Kind == ClassQuotaExhausted
	Reason  string    // free-text; error message or a summary
}

// Class mirrors arch §1's five outcomes.
type Class int

const (
	ClassOK Class = iota
	ClassQuotaExhausted
	ClassAuthError
	ClassTransient
	ClassFatal
)

func (c Class) String() string {
	switch c {
	case ClassOK:
		return "ok"
	case ClassQuotaExhausted:
		return "quota_exhausted"
	case ClassAuthError:
		return "auth_error"
	case ClassTransient:
		return "transient"
	case ClassFatal:
		return "fatal"
	}
	return "unknown"
}

// ClassifyRun reduces a full decoded transcript into one classification.
// Priority (first match wins):
//
//  1. Any rate_limit_event with Status == "exhausted" ⇒ quota_exhausted,
//     ResetAt from the event.
//  2. A Result with is_error=true where Result text mentions "usage limit"
//     or stop_reason contains "rate_limit" ⇒ quota_exhausted. If an
//     earlier rate_limit_event exists we use its ResetsAt; otherwise the
//     reset time is zero (callers must treat it as unknown).
//  3. Result.is_error=true with "unauthorized" or "not logged in" ⇒ auth_error.
//  4. Result.is_error=true otherwise ⇒ fatal.
//  5. No Result event at all ⇒ transient (process died mid-stream).
//  6. Otherwise ⇒ ok.
//
// The reset-time extraction policy is deliberately narrow: we only trust
// what the CLI actually emits; see VERSIONS.md for the pinned shape.
func ClassifyRun(evs []Event) Classification {
	var lastRateLimit *RateLimit
	var finalResult *Result
	for _, ev := range evs {
		switch v := ev.(type) {
		case *RateLimit:
			lastRateLimit = v
			if v.Status == "exhausted" {
				return Classification{
					Kind:    ClassQuotaExhausted,
					ResetAt: v.ResetsAt,
					Reason:  "rate_limit_event.status=exhausted",
				}
			}
		case *Result:
			finalResult = v
		}
	}

	if finalResult == nil {
		return Classification{Kind: ClassTransient, Reason: "no result event (stream truncated)"}
	}

	if !finalResult.IsError {
		return Classification{Kind: ClassOK}
	}

	text := finalResult.Result
	switch {
	case containsAny(text, "usage limit", "rate limit", "quota"):
		c := Classification{Kind: ClassQuotaExhausted, Reason: text}
		if lastRateLimit != nil {
			c.ResetAt = lastRateLimit.ResetsAt
		}
		return c
	case containsAny(text, "unauthorized", "not logged in", "authentication"):
		return Classification{Kind: ClassAuthError, Reason: text}
	default:
		return Classification{Kind: ClassFatal, Reason: text}
	}
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if indexFold(haystack, n) >= 0 {
			return true
		}
	}
	return false
}

// indexFold is a tiny case-insensitive substring check, kept local so we
// don't import strings just for this.
func indexFold(s, sub string) int {
	if len(sub) == 0 {
		return 0
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			if lower(s[i+j]) != lower(sub[j]) {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func lower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 32
	}
	return b
}

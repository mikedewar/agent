package pretendtime

// Now shares its name with time.Now but lives in a different package, so
// the analyzer must not flag it.
func Now() int { return 0 }

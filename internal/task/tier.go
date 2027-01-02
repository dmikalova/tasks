package task

import (
	"strconv"
	"strings"
)

// The tiers. A tier is a number: 1 is A, 2 is B and so on to 25, which is Y.
// The Reserve is 0 and sorts last.
const (
	// Reserve is the tier that comes after the letters.
	Reserve = 0
	// MaxTiers is the most lettered tiers of a docket.
	MaxTiers = 25
	// DefaultTiers is the lettered tiers of a new docket.
	DefaultTiers = 3
)

// ReserveName is the name of the Reserve in the API.
const ReserveName = "Reserve"

// TierName gives the name of a tier: "A" to "Y", or "Reserve" for 0.
func TierName(tier int) string {
	if tier < 1 || tier > MaxTiers {
		return ReserveName
	}

	return string(rune('A' + tier - 1))
}

// TierNames lists the tiers of a docket with the lettered tiers: "A", "B",
// "Reserve".
func TierNames(tiers int) []string {
	out := make([]string, 0, tiers+1)
	for t := 1; t <= tiers; t++ {
		out = append(out, TierName(t))
	}

	return append(out, ReserveName)
}

// ParseTier reads a tier: a letter "A" to "Y" of any case, or "reserve". The
// second result is false for any other text.
func ParseTier(s string) (int, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if strings.EqualFold(s, ReserveName) {
		return Reserve, true
	}

	if len(s) == 1 && s[0] >= 'A' && s[0] < 'A'+MaxTiers {
		return int(s[0]-'A') + 1, true
	}

	return 0, false
}

// IsNoTier reports whether a flag or a value clears the tier: "none".
func IsNoTier(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "none") }

// TierRank is the sort key of a tier: the letters in order, then the Reserve.
func TierRank(tier int) int {
	if tier == Reserve {
		return MaxTiers + 1
	}

	return tier
}

// TooHigh is the error for a tier that the docket does not have.
func TooHigh(tier, tiers int, docket string) error {
	return &Error{
		Kind: Invalid,
		Message: "tier " + TierName(
			tier,
		) + " is not in the docket " + quote(
			docket,
		) + ", which has " + strconv.Itoa(
			tiers,
		) + " tiers",
		Hint: "Add a tier first: tasks docket edit " + docket + " --tiers " + strconv.Itoa(tier),
	}
}

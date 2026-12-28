package gitflow

import (
	"sort"
	"strings"
)

// semver is the subset of SemVer precedence Tachograph needs for tag order.
type semver struct {
	major      string
	minor      string
	patch      string
	prerelease []string
}

// sortTags orders semantic-version tags highest first. Tags that are not
// SemVer (with an optional leading "v") follow alphabetically.
func sortTags(tags []string) {
	sort.SliceStable(tags, func(left, right int) bool {
		a, aOK := parseSemver(tags[left])
		b, bOK := parseSemver(tags[right])
		switch {
		case aOK && bOK:
			if order := compareSemver(a, b); order != 0 {
				return order > 0
			}

			return tags[left] < tags[right]
		case aOK:
			return true
		case bOK:
			return false
		default:
			return tags[left] < tags[right]
		}
	})
}

func parseSemver(value string) (semver, bool) {
	text := strings.TrimSpace(value)
	text = strings.TrimPrefix(strings.TrimPrefix(text, "v"), "V")
	if text == "" {
		return semver{}, false
	}
	if index := strings.IndexByte(text, '+'); index >= 0 {
		text = text[:index]
	}
	prerelease := ""
	if index := strings.IndexByte(text, '-'); index >= 0 {
		prerelease = text[index+1:]
		text = text[:index]
		if prerelease == "" {
			return semver{}, false
		}
	}
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	for _, part := range parts {
		if !numericIdentifier(part) {
			return semver{}, false
		}
	}
	result := semver{major: parts[0], minor: parts[1], patch: parts[2]}
	if prerelease != "" {
		result.prerelease = strings.Split(prerelease, ".")
		for _, identifier := range result.prerelease {
			if identifier == "" {
				return semver{}, false
			}
		}
	}

	return result, true
}

func numericIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}

	return true
}

func compareSemver(a, b semver) int {
	if order := compareNumericIdentifier(a.major, b.major); order != 0 {
		return order
	}
	if order := compareNumericIdentifier(a.minor, b.minor); order != 0 {
		return order
	}
	if order := compareNumericIdentifier(a.patch, b.patch); order != 0 {
		return order
	}
	switch {
	case len(a.prerelease) == 0 && len(b.prerelease) == 0:
		return 0
	case len(a.prerelease) == 0:
		return 1
	case len(b.prerelease) == 0:
		return -1
	}
	for index := 0; index < len(a.prerelease) && index < len(b.prerelease); index++ {
		left := a.prerelease[index]
		right := b.prerelease[index]
		leftNumeric := numericIdentifier(left)
		rightNumeric := numericIdentifier(right)
		switch {
		case leftNumeric && rightNumeric:
			if order := compareNumericIdentifier(left, right); order != 0 {
				return order
			}
		case leftNumeric:
			return -1
		case rightNumeric:
			return 1
		default:
			if order := strings.Compare(left, right); order != 0 {
				return order
			}
		}
	}
	switch {
	case len(a.prerelease) < len(b.prerelease):
		return -1
	case len(a.prerelease) > len(b.prerelease):
		return 1
	default:
		return 0
	}
}

// compareNumericIdentifier compares decimal strings without integer overflow.
func compareNumericIdentifier(left, right string) int {
	left = strings.TrimLeft(left, "0")
	right = strings.TrimLeft(right, "0")
	if left == "" {
		left = "0"
	}
	if right == "" {
		right = "0"
	}
	if len(left) != len(right) {
		if len(left) < len(right) {
			return -1
		}

		return 1
	}

	return strings.Compare(left, right)
}

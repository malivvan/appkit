package update

import (
	"fmt"
	"strconv"
	"strings"
)

// SemVer is a parsed semantic version.
type SemVer struct {
	Major, Minor, Patch int
	Pre                 string // prerelease identifiers (text after '-' and before '+')
}

// ParseSemVer parses versions like "v1.2.3", "1.2.3", "1.2", or "1.2.3-beta.1".
// Build metadata (after '+') is ignored.
func ParseSemVer(s string) (SemVer, error) {
	orig := s
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var pre string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return SemVer{}, fmt.Errorf("update: invalid version %q", orig)
	}
	nums := [3]int{}
	for i, p := range parts {
		if p == "" {
			return SemVer{}, fmt.Errorf("update: invalid version %q", orig)
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return SemVer{}, fmt.Errorf("update: invalid version %q", orig)
		}
		nums[i] = n
	}
	return SemVer{Major: nums[0], Minor: nums[1], Patch: nums[2], Pre: pre}, nil
}

// String renders the canonical "major.minor.patch[-pre]" form.
func (v SemVer) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// Compare returns -1, 0 or +1 for a<b, a==b, a>b following semver precedence
// (a prerelease sorts before its release).
func Compare(a, b SemVer) int {
	if c := cmpInt(a.Major, b.Major); c != 0 {
		return c
	}
	if c := cmpInt(a.Minor, b.Minor); c != 0 {
		return c
	}
	if c := cmpInt(a.Patch, b.Patch); c != 0 {
		return c
	}
	if a.Pre == "" && b.Pre == "" {
		return 0
	}
	if a.Pre == "" {
		return 1
	}
	if b.Pre == "" {
		return -1
	}
	return comparePre(a.Pre, b.Pre)
}

// IsNewer reports whether candidate is a newer semver than current.
func IsNewer(candidate, current string) (bool, error) {
	c, err := ParseSemVer(candidate)
	if err != nil {
		return false, err
	}
	cur, err := ParseSemVer(current)
	if err != nil {
		return false, err
	}
	return Compare(c, cur) > 0, nil
}

func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, aerr := strconv.Atoi(as[i])
		bn, berr := strconv.Atoi(bs[i])
		switch {
		case aerr == nil && berr == nil:
			if c := cmpInt(an, bn); c != 0 {
				return c
			}
		case aerr == nil:
			return -1 // numeric identifiers sort below alphanumeric ones
		case berr == nil:
			return 1
		default:
			if as[i] != bs[i] {
				if as[i] < bs[i] {
					return -1
				}
				return 1
			}
		}
	}
	return cmpInt(len(as), len(bs))
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

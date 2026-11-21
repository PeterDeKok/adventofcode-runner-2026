package update

import (
	"fmt"
	"strconv"
	"strings"
)

// Semver is a release version vMAJOR.MINOR.PATCH[-PRE].
type Semver struct {
	Major, Minor, Patch int
	Pre                 string
}

// ParseSemver parses "v1.2.3" or "v1.2.3-rc.1".
func ParseSemver(s string) (Semver, error) {
	var v Semver
	core, pre, _ := strings.Cut(strings.TrimPrefix(s, "v"), "-")
	if !strings.HasPrefix(s, "v") {
		return v, fmt.Errorf("version %q: want vMAJOR.MINOR.PATCH", s)
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("version %q: want vMAJOR.MINOR.PATCH", s)
	}
	nums := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || (len(p) > 1 && p[0] == '0') {
			return v, fmt.Errorf("version %q: want vMAJOR.MINOR.PATCH", s)
		}
		nums[i] = n
	}
	return Semver{nums[0], nums[1], nums[2], pre}, nil
}

func (v Semver) String() string {
	s := fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// Less orders versions; a pre-release sorts before its release.
func (v Semver) Less(o Semver) bool {
	switch {
	case v.Major != o.Major:
		return v.Major < o.Major
	case v.Minor != o.Minor:
		return v.Minor < o.Minor
	case v.Patch != o.Patch:
		return v.Patch < o.Patch
	case v.Pre == o.Pre:
		return false
	case v.Pre == "":
		return false
	case o.Pre == "":
		return true
	}
	return v.Pre < o.Pre
}

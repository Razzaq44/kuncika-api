package platform

import (
	"regexp"
	"strings"
)

var publicIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ParsePublicID(raw string) (string, bool) {
	normalized := strings.ToLower(raw)
	return normalized, publicIDPattern.MatchString(normalized)
}

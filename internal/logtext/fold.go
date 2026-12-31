// Package logtext provides the same case folding for search, rules and guides.
package logtext

import "strings"

// Fold merges the dotted and dotless forms used by Turkish and English logs.
// Other accents are significant.
func Fold(value string) string {
	return strings.ReplaceAll(strings.ToLower(value), "ı", "i")
}

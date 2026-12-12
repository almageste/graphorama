package domain

import (
	"regexp"
	"strings"
)

const maxSlugLength = 80

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Common accented letters in French and in Western Europe.
var accents = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a",
	"ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "í", "i", "ì", "i",
	"ô", "o", "ö", "o", "ó", "o", "ò", "o", "õ", "o", "ø", "o",
	"ù", "u", "û", "u", "ü", "u", "ú", "u",
	"ÿ", "y", "ý", "y", "ñ", "n", "œ", "oe", "æ", "ae", "ß", "ss",
)

// Slugify turns a free label (“Lake at Dawn”) into a URL identifier (“lake-at-dawn”).
func Slugify(label string) string {
	label = accents.Replace(strings.ToLower(label))
	var b strings.Builder
	dash := false
	for _, r := range label {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if b.Len() > 0 && !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if len(s) > maxSlugLength {
		s = strings.TrimRight(s[:maxSlugLength], "-")
	}
	return s
}

// IsValidSlug tells whether s can be used as a URL identifier.
func IsValidSlug(s string) bool {
	return len(s) > 0 && len(s) <= maxSlugLength && slugPattern.MatchString(s)
}

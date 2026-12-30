package domain

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// duplicateSuffix: darktable numbers the duplicates of a photo “_01”, “_02”…
	duplicateSuffix = regexp.MustCompile(`_\d{2}$`)
	digitRuns       = regexp.MustCompile(`\d{3,}`)
	// sizeLike could also be a width in pixels or a year added to the name of an export.
	sizeLike = regexp.MustCompile(`^[1-9]\d{2,3}$`)
)

func shotNumbers(name string) []string {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	base = duplicateSuffix.ReplaceAllString(strings.TrimSuffix(base, path.Ext(base)), "")
	return digitRuns.FindAllString(base, -1)
}

// ShotNumber is the number a camera gave to a file, read from its name: “1010234” for
// “P1010234_01.jpg” or “P1010234-2048.jpg”. Empty if the name has none, for a renamed file.
func ShotNumber(name string) string {
	n, _ := shotNumber(shotNumbers(name))
	return n
}

// shotNumber chooses among the numbers of a name; sure is false if it could be another one.
func shotNumber(runs []string) (number string, sure bool) {
	if len(runs) == 0 {
		return "", false
	}
	for _, r := range slices.Backward(runs) {
		if !sizeLike.MatchString(r) {
			return r, true
		}
	}
	return runs[0], len(runs) == 1
}

// SameShotNumber compares the names of the files of two photos, export and original. sure is false
// if the names do not tell: same is then true, because it cannot be excluded.
func SameShotNumber(a, b []string) (same, sure bool) {
	different := false
	for _, x := range a {
		for _, y := range b {
			rx, ry := shotNumbers(x), shotNumbers(y)
			nx, sureX := shotNumber(rx)
			ny, sureY := shotNumber(ry)
			switch {
			case nx == "" || ny == "":
			case slices.Equal(rx, ry) || (sureX && sureY && nx == ny):
				return true, true
			case sureX && sureY:
				different = true
			}
		}
	}
	return !different, false
}

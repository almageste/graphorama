package domain

import (
	"path"
	"regexp"
	"strings"
)

var (
	// duplicateSuffix: darktable numbers the duplicates of a photo “_01”, “_02”…
	duplicateSuffix = regexp.MustCompile(`_\d{2}$`)
	digitRuns       = regexp.MustCompile(`\d{3,}`)
)

// ShotNumber is the number a camera gave to a file, read from its name: “1010234” for
// “P1010234_01.jpg”. Empty if the name has none, for a renamed file.
func ShotNumber(name string) string {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	base = duplicateSuffix.ReplaceAllString(strings.TrimSuffix(base, path.Ext(base)), "")
	runs := digitRuns.FindAllString(base, -1)
	if len(runs) == 0 {
		return ""
	}
	return runs[len(runs)-1]
}

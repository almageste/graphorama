package domain

import "testing"

func TestShotNumber(t *testing.T) {
	for name, want := range map[string]string{
		"P1010234.RW2": "1010234", "P1010234_01.jpg": "1010234", "1410763.jpg": "1410763", "2026-05-01_DSC0042.JPG": "0042",
		"Alps/exported/P1010234.jpg": "1010234", `C:\photos\IMG_0815.jpg`: "0815", "evening-2.jpg": "", "lake.jpg": "", "": "",
	} {
		if got := ShotNumber(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

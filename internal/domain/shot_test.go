package domain

import "testing"

func TestShotNumber(t *testing.T) {
	for name, want := range map[string]string{
		"P1010234.RW2": "1010234", "P1010234_01.jpg": "1010234", "1410763.jpg": "1410763", "2026-05-01_DSC0042.JPG": "0042",
		"Alps/exported/P1010234.jpg": "1010234", `C:\photos\IMG_0815.jpg`: "0815", "evening-2.jpg": "", "lake.jpg": "", "": "",
		"P1010234-2048.jpg": "1010234", "DSC_0001-2026.jpg": "0001", "IMG_1234-2048.jpg": "1234",
	} {
		if got := ShotNumber(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestSameShotNumber(t *testing.T) {
	for _, c := range []struct {
		a, b       []string
		same, sure bool
	}{
		{[]string{"P1010001.jpg"}, []string{"P1010001_01.jpg"}, true, true},
		{[]string{"P1010001.jpg"}, []string{"P1010002.jpg"}, false, false},
		// The size or the year added to the name of an export is not the number of the shot.
		{[]string{"P1010001-2048.jpg"}, []string{"P1010002-2048.jpg"}, false, false},
		{[]string{"P1010001-2048.jpg"}, []string{"P1010001-4096.jpg"}, true, true},
		{[]string{"DSC_0001-2026.jpg"}, []string{"DSC_0002-2026.jpg"}, false, false},
		{[]string{"2026-05-01_DSC0042.jpg"}, []string{"2026-05-01_DSC0043.jpg"}, false, false},
		{[]string{"IMG_1234.jpg"}, []string{"IMG_1235.jpg"}, false, false},
		// Here, nothing tells which number is that of the shot.
		{[]string{"IMG_1234-2048.jpg"}, []string{"IMG_1235-2048.jpg"}, true, false},
		{[]string{"IMG_1234.jpg"}, []string{"IMG_1234-2048.jpg"}, true, false},
		{[]string{"lake.jpg"}, []string{"P1010001.jpg"}, true, false},
		// The RAW decides when the export was renamed.
		{[]string{"P1010001.RW2", "out/P1010001.jpg"}, []string{"lake-2048.jpg", "P1010002.RW2"}, false, false},
		{[]string{"P1010001.RW2", "out/P1010001.jpg"}, []string{"lake-2048.jpg", "P1010001.RW2"}, true, true},
		{nil, []string{"P1010001.jpg"}, true, false},
	} {
		if same, sure := SameShotNumber(c.a, c.b); same != c.same || sure != c.sure {
			t.Errorf("%q, %q: %v, %v", c.a, c.b, same, sure)
		}
	}
}

package qrcode

import (
	"strings"
	"testing"

	"rsc.io/qr"
)

// The drawing is read back module by module and compared with the code.
func TestTerminal(t *testing.T) {
	const text = "otpauth://totp/Graphorama:portfolio?secret=ABCDEFGHIJKLMNOPQRSTUVWXYZ234567&issuer=Graphorama"
	var out strings.Builder
	if err := Terminal(&out, text); err != nil {
		t.Fatal(err)
	}
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if want := (code.Size + 2*quietZone + 1) / 2; len(lines) != want {
		t.Fatalf("%d lines, want %d", len(lines), want)
	}
	for i, line := range lines {
		line = strings.TrimSuffix(strings.TrimPrefix(line, "\x1b[30;107m"), "\x1b[0m")
		cells := []rune(line)
		if len(cells) != code.Size+2*quietZone {
			t.Fatalf("line %d: %d characters", i, len(cells))
		}
		for j, c := range cells {
			x, y := j-quietZone, 2*i-quietZone
			if top := c == '█' || c == '▀'; top != code.Black(x, y) {
				t.Fatalf("module %d,%d: %q", x, y, c)
			}
			if bottom := c == '█' || c == '▄'; bottom != code.Black(x, y+1) {
				t.Fatalf("module %d,%d: %q", x, y+1, c)
			}
		}
	}
}

func TestPath(t *testing.T) {
	size, path, err := Path("otpauth://totp/Graphorama:portfolio?secret=ABCDEFGHIJKLMNOPQRSTUVWXYZ234567&issuer=Graphorama")
	if err != nil {
		t.Fatal(err)
	}
	// The top left finder pattern: 7 modules, after the margin of 4.
	if !strings.HasPrefix(path, "M4 4h7v1h-7z") || size < 29+8 || (size-8-17)%4 != 0 {
		t.Errorf("size %d, path %.40s", size, path)
	}
}

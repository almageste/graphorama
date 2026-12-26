package exif

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// The upload page of the admin reads the shooting data in the browser (F-39), with its own code:
// both must give the same result for the same file.
func TestBrowserReadsTheSameData(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	jpg := smallJPEG(t)
	shot := func(shutter [2]uint32, date, offset string) []byte {
		ifd := []field{{0x829a, 5, shutter}, {0x829d, 5, [2]uint32{28, 10}}, {0x8827, 3, uint16(800)}, {0x9003, 2, date}}
		if offset != "" {
			ifd = append(ifd, field{0x9011, 2, offset})
		}
		return withAPP1(jpg, buildTIFF(binary.BigEndian, []field{{0x010f, 2, "NIKON CORPORATION"}, {0x0110, 2, "NIKON Z 6"}, {0x0112, 3, uint16(6)}}, ifd, false))
	}
	files := map[string][]byte{
		"little endian, GPS": withAPP1(jpg, g9(binary.LittleEndian, true)),
		"big endian":         withAPP1(jpg, g9(binary.BigEndian, false)),
		"no metadata":        jpg,
		"slow, offset":       shot([2]uint32{4, 10}, "2024:02:29 23:59:59", "+02:00"),
		"long exposure":      shot([2]uint32{15, 1}, "2024:02:30 10:00:00", ""),
		"fraction":           shot([2]uint32{10, 1250}, "2023:07:01 08:00:00", "Z"),
		"third of a second":  shot([2]uint32{1, 3}, "0000:00:00 00:00:00", ""),
		"zero denominator":   shot([2]uint32{1, 0}, "", ""),
		"truncated":          withAPP1(jpg, g9(binary.LittleEndian, true)[:90]),
	}
	type result struct {
		Orientation int            `json:"orientation"`
		TakenAt     *time.Time     `json:"takenAt"`
		Technical   map[string]any `json:"technical"`
		HasGPS      bool           `json:"hasGPS"`
	}
	script, err := filepath.Abs("../../../themes/default/static/photo-file.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(node, "--input-type=module", "-e", `
import { readFileSync } from 'node:fs';
const source = readFileSync(process.argv[1], 'utf8');
const { readMetadata } = await import('data:text/javascript;base64,' + Buffer.from(source).toString('base64'));
console.log(JSON.stringify(readMetadata(new Uint8Array(Buffer.from(process.argv[2], 'base64')))));`,
				script, base64.StdEncoding.EncodeToString(content))
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("node: %v", err)
			}
			var got result
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("%s: %v", out, err)
			}
			want, err := Reader{}.Read(content)
			if err != nil {
				return // damaged file: the browser only had to survive it
			}
			tech := map[string]any{}
			for key, v := range map[string]any{"camera": want.Technical.Camera, "lens": want.Technical.Lens, "shutter": want.Technical.Shutter,
				"focal_mm": want.Technical.FocalMM, "aperture": want.Technical.Aperture, "iso": float64(want.Technical.ISO)} {
				if !reflect.ValueOf(v).IsZero() {
					tech[key] = v
				}
			}
			if !reflect.DeepEqual(got.Technical, tech) {
				t.Errorf("technical data: browser %v, command line %v", got.Technical, tech)
			}
			if (got.TakenAt == nil) != (want.TakenAt == nil) || (got.TakenAt != nil && !got.TakenAt.Equal(*want.TakenAt)) {
				t.Errorf("date: browser %v, command line %v", got.TakenAt, want.TakenAt)
			}
			if got.Orientation != want.Orientation {
				t.Errorf("orientation: browser %d, command line %d", got.Orientation, want.Orientation)
			}
			if got.HasGPS != want.HasGPS {
				t.Errorf("GPS: browser %v, command line %v", got.HasGPS, want.HasGPS)
			}
		})
	}
}

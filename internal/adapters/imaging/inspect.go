package imaging

import (
	"encoding/binary"
	"fmt"
)

// MetadataSegments lists the metadata segments of a JPEG: APP1 to APP15 (EXIF, XMP, ICC, IPTC…) and
// comments. An empty list guarantees a file without EXIF nor GPS (S-02). APP0 (JFIF) only holds the
// pixel density and is not counted.
func MetadataSegments(b []byte) ([]string, error) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil, fmt.Errorf("not a JPEG")
	}
	var out []string
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return out, fmt.Errorf("marker expected at byte %d", i)
		}
		m := b[i+1]
		switch {
		case m == 0xFF:
			i++
			continue
		case m == 0xDA || m == 0xD9: // start of the image data: no more headers after it
			return out, nil
		case m >= 0xD0 && m <= 0xD7:
			i += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if size < 2 || i+2+size > len(b) {
			return out, fmt.Errorf("truncated segment at byte %d", i)
		}
		if m >= 0xE1 && m <= 0xEF {
			out = append(out, fmt.Sprintf("APP%d", m-0xE0))
		} else if m == 0xFE {
			out = append(out, "COM")
		}
		i += 2 + size
	}
	return out, nil
}

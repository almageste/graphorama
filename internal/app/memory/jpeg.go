package memory

import (
	"bytes"
	"image"
	"image/jpeg"
	"sync"
)

var jpegCache sync.Map // [2]int → []byte

// JPEG returns a plain JPEG of w × h px, without metadata: a valid web file for tests (the server
// reads the header of every web file before publishing).
func JPEG(w, h int) []byte {
	if b, ok := jpegCache.Load([2]int{w, h}); ok {
		return bytes.Clone(b.([]byte))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 10}); err != nil {
		panic(err)
	}
	jpegCache.Store([2]int{w, h}, buf.Bytes())
	return bytes.Clone(buf.Bytes())
}

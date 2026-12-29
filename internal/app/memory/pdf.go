package memory

import (
	"bytes"
	"fmt"
	"io"
	"regexp"

	"github.com/almageste/graphorama/internal/app"
)

// PDF returns a small valid PDF with blank pages, for tests.
func PDF(pages int) []byte {
	var b bytes.Buffer
	offsets := []int{}
	object := func(format string, args ...any) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n"+format+"\nendobj\n", append([]any{len(offsets)}, args...)...)
	}
	b.WriteString("%PDF-1.6\n")
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", i+3)
	}
	object("<< /Type /Catalog /Pages 2 0 R >>")
	object("<< /Type /Pages /Count %d /Kids [ %s] >>", pages, kids)
	for range pages {
		object("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 810] >>")
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, start)
	return b.Bytes()
}

// BookInspector counts the pages of simple PDFs, whose objects are not compressed.
type BookInspector struct{}

var _ app.BookInspector = BookInspector{}

var pdfPage = regexp.MustCompile(`/Type\s*/Page\b`)

func (BookInspector) CountPages(r io.ReaderAt, size int64) (int, error) {
	body, err := io.ReadAll(io.NewSectionReader(r, 0, size))
	if err != nil {
		return 0, err
	}
	n := len(pdfPage.FindAll(body, -1))
	switch {
	case !bytes.HasPrefix(body, []byte("%PDF-")) || n == 0:
		return 0, app.ErrUnreadableBookFile
	case bytes.Contains(body, []byte("/Encrypt")):
		return 0, app.ErrProtectedBookFile
	}
	return n, nil
}

package contracttest

import (
	"bytes"
	"errors"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

// BookInspector checks the contract of app.BookInspector (F-44).. pdf builds a valid file with
// blank pages (memory.PDF).
func BookInspector(t *testing.T, inspector app.BookInspector, pdf func(pages int) []byte) {
	count := func(body []byte) (int, error) {
		return inspector.CountPages(bytes.NewReader(body), int64(len(body)))
	}
	for _, pages := range []int{1, 33, 200} {
		if n, err := count(pdf(pages)); err != nil || n != pages {
			t.Errorf("%d pages counted, %v; want %d", n, err, pages)
		}
	}
	locked := bytes.Replace(pdf(2), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt << /Filter /Standard /V 1 /R 2 /P -4 /O (12345678901234567890123456789012) /U (12345678901234567890123456789012) >> /ID [(1) (1)]"), 1)
	if _, err := count(locked); !errors.Is(err, app.ErrProtectedBookFile) {
		t.Errorf("protected file: %v, want ErrProtectedBookFile", err)
	}
	for name, body := range map[string][]byte{"empty": nil, "JPEG": []byte("\xff\xd8\xff\xe0 not a PDF"), "text": []byte("Hello"), "no page": pdf(0)} {
		if _, err := count(body); !errors.Is(err, app.ErrUnreadableBookFile) {
			t.Errorf("%s: %v, want ErrUnreadableBookFile", name, err)
		}
	}
}

package pdf

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/contracttest"
)

func TestContract(t *testing.T) {
	contracttest.BookInspector(t, Inspector{}, memory.PDF)
}

// Today's software protects a PDF with AES-256, which the library does not open.
func TestModernProtection(t *testing.T) {
	body := bytes.Replace(memory.PDF(2), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt << /Filter /Standard /V 5 /R 6 /Length 256 >> /ID [(1) (1)]"), 1)
	if _, err := (Inspector{}).CountPages(bytes.NewReader(body), int64(len(body))); !errors.Is(err, app.ErrProtectedBookFile) {
		t.Errorf("%v, want ErrProtectedBookFile", err)
	}
}

// A damaged file is an error of the photographer's file, never a crash of the server.
func TestDamagedFiles(t *testing.T) {
	whole := string(memory.PDF(3))
	for name, body := range map[string]string{
		"cut in the middle":  whole[:len(whole)/2],
		"cut near the end":   whole[:len(whole)-20],
		"no page tree":       strings.Replace(whole, "/Pages 2 0 R", "/Pages 9 0 R", 1),
		"negative count":     strings.Replace(whole, "/Count 3", "/Count -3", 1),
		"wrong table offset": strings.Replace(whole, "startxref\n", "startxref\n9", 1),
	} {
		if n, err := (Inspector{}).CountPages(bytes.NewReader([]byte(body)), int64(len(body))); !errors.Is(err, app.ErrUnreadableBookFile) {
			t.Errorf("%s: %d pages, %v", name, n, err)
		}
	}
}

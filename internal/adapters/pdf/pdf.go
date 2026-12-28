// Package pdf reads the structure of the PDF of a book (F-44). It renders nothing: the number of
// pages comes from the page tree, a few kilobytes even in a very large file.
package pdf

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ledongthuc/pdf"

	"github.com/almageste/graphorama/internal/app"
)

// Inspector implements app.BookInspector.
type Inspector struct{}

var _ app.BookInspector = Inspector{}

func (Inspector) CountPages(r io.ReaderAt, size int64) (pages int, err error) {
	// The library panics on some malformed files.
	defer func() {
		if x := recover(); x != nil {
			pages, err = 0, fmt.Errorf("%v: %w", x, app.ErrUnreadableBookFile)
		}
	}()
	doc, err := pdf.NewReader(r, size)
	// The library knows the older ciphers only, and names the others in its message.
	if errors.Is(err, pdf.ErrInvalidPassword) || (err != nil && strings.Contains(err.Error(), "encryption")) {
		return 0, app.ErrProtectedBookFile
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", err, app.ErrUnreadableBookFile)
	}
	// A PDF that opens without a password but restricts printing is refused by labs too.
	if !doc.Trailer().Key("Encrypt").IsNull() {
		return 0, app.ErrProtectedBookFile
	}
	if pages = doc.NumPage(); pages <= 0 {
		return 0, fmt.Errorf("no page: %w", app.ErrUnreadableBookFile)
	}
	return pages, nil
}

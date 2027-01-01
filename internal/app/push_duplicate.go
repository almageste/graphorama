package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// A photo already online, sent again (F-88): push never creates a duplicate by accident.

// ErrDuplicatePhoto: the file looks like a photo already online, and nobody said what to do.
var ErrDuplicatePhoto = errors.New("this photo seems to be online already")

// ErrDuplicateSkipped: the user chose not to send the file.
var ErrDuplicateSkipped = errors.New("skipped: nothing was sent")

// DuplicateError carries the photos online that the file could be.
type DuplicateError struct{ Matches []RemoteMatch }

func (e *DuplicateError) Error() string {
	names := make([]string, 0, len(e.Matches))
	for _, m := range e.Matches {
		names = append(names, fmt.Sprintf("“%s” (%s)", m.Photo.Title, m.Photo.Slug))
	}
	return fmt.Sprintf("%v: %s", ErrDuplicatePhoto, strings.Join(names, ", "))
}

func (e *DuplicateError) Unwrap() error { return ErrDuplicatePhoto }

// DuplicateFunc asks what to do with a file that looks like photos already online: it returns the
// photo whose image is to be replaced, or nil for a second version. ErrDuplicateSkipped: neither.
type DuplicateFunc func(matches []RemoteMatch) (replace *RemoteMatch, err error)

// recognize decides which photo online the push updates. A nil target is a new photo; asked means
// that its image is replaced knowingly.
func (uc PushPhoto) recognize(ctx context.Context, req RecognizeRequest, known *RemotePhoto, opts PushOptions) (target *RemoteMatch, asked bool, err error) {
	matches, err := uc.Client.Recognize(ctx, req)
	if errors.Is(err, ErrSourcesUnsupported) {
		return nil, false, err // older server: only the identity counts (F-24)
	}
	if err != nil {
		return nil, false, fmt.Errorf("check before sending: %w", err)
	}
	if known != nil {
		for i, m := range matches {
			if m.Photo.ID == known.ID {
				return &matches[i], false, nil
			}
		}
		return &RemoteMatch{Photo: *known, Reason: MatchPlace, Certain: true}, false, nil
	}
	if len(matches) == 0 {
		return nil, false, nil
	}
	first := &matches[0]
	if first.Reason == MatchIdentity {
		return first, false, nil
	}
	// The same file: an identifier added to the description file afterwards, or removed from it. Two
	// different identifiers are a choice of the photographer.
	if first.Reason == MatchFile && len(matches) == 1 &&
		!(strings.HasPrefix(first.Photo.SourceHash, identifierPrefix) && strings.HasPrefix(req.Photo.SourceHash, identifierPrefix)) {
		return first, false, nil
	}
	switch {
	case opts.NewVersion:
		return nil, false, nil
	case opts.Replace && len(matches) == 1 && first.Certain:
		return first, true, nil
	case opts.Duplicate == nil || opts.DryRun:
		return nil, false, &DuplicateError{Matches: matches}
	}
	target, err = opts.Duplicate(matches)
	return target, target != nil, err
}

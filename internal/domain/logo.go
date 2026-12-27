package domain

import (
	"errors"
	"fmt"
	"strings"
)

// LogoID identifies a logo file.
type LogoID string

// Logo refers to the picture shown at the top of the site (F-67); its size avoids moving the page
// when it loads.
type Logo struct {
	ID     LogoID `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Header is what the top of the site shows.
type Header string

const (
	HeaderName Header = ""
	HeaderLogo Header = "logo"
)

// LogoSize is the size of the logo on the site.
type LogoSize string

const (
	LogoSmall  LogoSize = "small"
	LogoMedium LogoSize = ""
	LogoLarge  LogoSize = "large"
)

var ErrInvalidLogo = errors.New("invalid logo setting")

// MaxIntro is the maximum length of the presentation on the home page.
const MaxIntro = 600

func (s PortfolioSettings) checkHeader() error {
	switch s.Header {
	case HeaderName, HeaderLogo:
	default:
		return fmt.Errorf("header %q: %w", s.Header, ErrInvalidLogo)
	}
	switch s.LogoSize {
	case LogoSmall, LogoMedium, LogoLarge:
	default:
		return fmt.Errorf("size %q: %w", s.LogoSize, ErrInvalidLogo)
	}
	if s.Header == HeaderLogo && s.Logo.ID == "" {
		return fmt.Errorf("no file: %w", ErrInvalidLogo)
	}
	return nil
}

// nameSeparator splits the name of a portfolio: “Lou Martin · Photographs”.
const nameSeparator = " · "

// SplitName separates the name shown at the top of the site from its subtitle.
func SplitName(full string) (name, subtitle string) {
	name, subtitle, _ = strings.Cut(full, nameSeparator)
	return name, subtitle
}

// JoinName is the opposite of SplitName.
func JoinName(name, subtitle string) string {
	name, subtitle = strings.TrimSpace(name), strings.TrimSpace(subtitle)
	if name == "" || subtitle == "" {
		return name
	}
	return name + nameSeparator + subtitle
}

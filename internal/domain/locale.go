package domain

import "errors"

// Locale is the language of the interface of a portfolio, gallery and administration (F-55).
type Locale string

const (
	LocaleFrench  Locale = "fr"
	LocaleEnglish Locale = "en"
)

// DefaultLocale applies to portfolios that have not chosen a language.
const DefaultLocale = LocaleFrench

// Locales are the languages the interface exists in.
var Locales = []Locale{LocaleFrench, LocaleEnglish}

// ErrInvalidLocale: the interface does not exist in this language.
var ErrInvalidLocale = errors.New("unknown language")

// Package domain holds the entities and business rules of Graphorama. It only imports the standard
// library (SPEC §6).
package domain

// Typed identifiers: the compiler refuses a PhotoID where a PortfolioID is expected.
type (
	PortfolioID string
	PhotoID     string
	SeriesID    string
	TagID       string
	ProductID   string
	OrderID     string
	UserID      string
)

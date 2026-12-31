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
	// PaymentAccountID identifies the payment account of a portfolio (F-47).
	PaymentAccountID string
	// EditionID identifies a limited edition (F-70), CopyID one of its copies.
	EditionID string
	CopyID    string
	// ReservationID identifies the prints held by a payment page (F-72).
	ReservationID string
	// ArtistID identifies an artist of a portfolio (F-76).
	ArtistID string
	// BookID identifies a photo book (F-44).
	BookID string
	// FriendID identifies a friendly site in the list of a portfolio (F-92).
	FriendID string
)

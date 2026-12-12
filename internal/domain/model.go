package domain

import "time"

// Business model (SPEC §8). Every entity carries its PortfolioID (F-51). These types were laid down
// in J0; their rules come with the milestones that use them.

type PhotoStatus string

const (
	PhotoDraft     PhotoStatus = "draft"
	PhotoPublished PhotoStatus = "published"
	PhotoHidden    PhotoStatus = "hidden"
)

// TechnicalData groups the shooting data displayed on the photo page (F-04). It comes from the
// database, never from the published file (S-02).
type TechnicalData struct {
	Camera   string
	Lens     string
	FocalMM  float64
	Aperture float64
	Shutter  string
	ISO      int
}

type Photo struct {
	ID          PhotoID
	PortfolioID PortfolioID
	SourceHash  string
	// SourceDigest is the SHA-256 hash of the last source file sent (empty if unknown).
	SourceDigest string
	Slug         string
	Title        string
	CaptionMD    string
	TakenAt      *time.Time
	Technical    TechnicalData
	Width        int
	Height       int
	WebKeyPrefix string
	PrintKey     string // empty if the photo is not for sale
	Status       PhotoStatus
	Featured     bool
	// Series lists the series of the photo: a photo can belong to several series, with its own rank
	// in each (F-10). When read, they follow the order of the series.
	Series []SeriesMembership
	// Position is the rank of the photo outside series (general lists in manual order).
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SeriesMembership places a photo in a series, at a given rank (manual order, F-02).
type SeriesMembership struct {
	SeriesID SeriesID
	Position int
}

type Series struct {
	ID            SeriesID
	PortfolioID   PortfolioID
	Slug          string
	Title         string
	DescriptionMD string
	Position      int
}

type Tag struct {
	ID          TagID
	PortfolioID PortfolioID
	Slug        string
	Label       string
}

type ProductKind string

const (
	ProductPrint  ProductKind = "print"
	ProductObject ProductKind = "object"
	ProductBook   ProductKind = "book"
)

type Product struct {
	ID          ProductID
	PortfolioID PortfolioID
	Kind        ProductKind
	Label       string
	Provider    string // manual, gelato, lulu
	ProviderRef string
	PriceCents  int
	Currency    string
	Active      bool
}

type OrderStatus string

const (
	OrderPaid      OrderStatus = "paid"
	OrderSentToLab OrderStatus = "sent_to_lab"
	OrderShipped   OrderStatus = "shipped"
	OrderCancelled OrderStatus = "cancelled"
)

type Order struct {
	ID          OrderID
	PortfolioID PortfolioID
	PhotoID     PhotoID
	ProductID   ProductID
	Quantity    int
	AmountCents int
	Currency    string
	Status      OrderStatus
	CreatedAt   time.Time
}

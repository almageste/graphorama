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
	// CleanKey is the private copy without a watermark, at the largest web size (F-93): the web files
	// can be made again from it. Empty for a photo sent without one.
	CleanKey string
	Status   PhotoStatus
	Featured bool
	// ArtistID is the author (F-76); empty: the default artist of the portfolio, see AuthorOf.
	ArtistID ArtistID
	// Series lists the series of the photo: a photo can belong to several series, with its own rank
	// in each (F-10). When read, they follow the order of the series.
	Series []SeriesMembership
	// Position is the rank of the photo outside series (general lists in manual order).
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
	// Revision increases each time the photo is changed, by the CLI or the admin. PushRevision is
	// the revision left by the last CLI push: if they differ, the photo was changed elsewhere
	// since, and a new push asks for confirmation (F-31).
	Revision     int
	PushRevision int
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
	ProductPrint ProductKind = "print"
	// ProductNumbered is a print sold only in limited editions (F-70): a photo that offers it shows it
	// once it has an edition in this size.
	ProductNumbered ProductKind = "numbered_print"
	ProductObject   ProductKind = "object"
	ProductBook     ProductKind = "book"
)

// ProductKinds are the known types, in the order offered.
var ProductKinds = []ProductKind{ProductPrint, ProductNumbered, ProductObject, ProductBook}

type Product struct {
	ID          ProductID
	PortfolioID PortfolioID
	Kind        ProductKind
	Label       string
	Provider    string // manual, gelato
	ProviderRef string
	PriceCents  int
	Currency    string
	Active      bool
	// ShippingGroup is empty for a product without a group. OwnShipping: Shipping replaces the rate of
	// the group (F-80).
	ShippingGroup ShippingGroupID
	OwnShipping   bool
	Shipping      ShippingRate
}

type OrderStatus string

const (
	OrderPaid      OrderStatus = "paid"
	OrderSentToLab OrderStatus = "sent_to_lab"
	OrderShipped   OrderStatus = "shipped"
	OrderCancelled OrderStatus = "cancelled"
)

// Order is a paid order (J4: payment webhook), tracked from the admin (F-35).
type Order struct {
	ID          OrderID
	PortfolioID PortfolioID
	// Number is the number of the order within the portfolio (1, 2…), given when it is recorded.
	Number int
	// Items are the items of the order (cart, Q-03), in the order of the cart.
	Items       []OrderItem
	AmountCents int
	// ShippingCents is the part of AmountCents paid for shipping (F-80).
	ShippingCents int
	Currency      string
	Status        OrderStatus
	// TrackingToken is the unguessable identifier of the page of the buyer (F-46), given when the
	// order is recorded.
	TrackingToken string
	// PaymentProvider and PaymentRef identify the payment (S-06: one order per payment).
	PaymentProvider, PaymentRef string
	// Reservation is the one of the payment page (F-72); only used when the order is recorded.
	Reservation ReservationID
	// Test: paid in the test mode of the provider, without real money.
	Test                        bool
	CustomerName, CustomerEmail string
	Shipping                    Address
	PrintProviderRef            string
	CreatedAt                   time.Time
	SentToLabAt, ShippedAt      *time.Time
	CancelledAt                 *time.Time
	// AdminNotifiedAt and CustomerNotifiedAt date the sending of the order emails to the
	// photographer and to the buyer (F-41, F-42); nil until they are sent.
	AdminNotifiedAt, CustomerNotifiedAt *time.Time
}

// OrderItem is an item of an order: a photo in one size, in one or more copies, or a book, which has no
// PhotoID: its product identifies it, and PhotoTitle is its title. The title and the
// label are those at the time of purchase (history).
type OrderItem struct {
	PhotoID         PhotoID
	ProductID       ProductID
	Quantity        int
	UnitAmountCents int
	PhotoTitle      string
	ProductLabel    string
	// Edition is set for a print of a limited edition (F-72).
	Edition *OrderEdition
}

// OrderEdition is the print of a limited edition sold with an item.
type OrderEdition struct {
	ID EditionID
	// CopyID identifies the line of the register, given when the order is recorded.
	CopyID CopyID
	// ArtistID is the author of the photo at the time of the sale, who signs the print (F-74); empty if
	// the portfolio had no artist.
	ArtistID ArtistID
	// Number and Size read “number 3 of 30”, as sold. Number 0: the edition was sold out when the
	// payment was confirmed, the item is to be refunded.
	Number, Size int
}

// Address is a delivery address.
type Address struct {
	Name       string `json:"name,omitempty"`
	Line1      string `json:"line1,omitempty"`
	Line2      string `json:"line2,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
	City       string `json:"city,omitempty"`
	Country    string `json:"country,omitempty"`
}

package domain

// PrintState is the progress of an order at a print provider (F-43), whatever its own vocabulary.
type PrintState string

const (
	// PrintPending: not at the provider yet.
	PrintPending PrintState = "pending"
	// PrintDraft: prepared at the provider, printed only once confirmed there.
	PrintDraft PrintState = "draft"
	// PrintReceived: accepted, not printed yet.
	PrintReceived PrintState = "received"
	// PrintOnHold: the provider waits for the photographer (payment, approval…).
	PrintOnHold PrintState = "on_hold"
	// PrintInProduction: being printed, or printed and not shipped yet.
	PrintInProduction PrintState = "in_production"
	PrintShipped      PrintState = "shipped"
	PrintDelivered    PrintState = "delivered"
	// PrintReturned: the parcel went back to the sender.
	PrintReturned  PrintState = "returned"
	PrintCancelled PrintState = "cancelled"
	// PrintFailed: the provider gave up (unreadable file…).
	PrintFailed PrintState = "failed"
)

// Underway tells whether the provider takes care of the order: nothing is left to do by hand.
func (s PrintState) Underway() bool {
	switch s {
	case PrintReceived, PrintOnHold, PrintInProduction, PrintShipped, PrintDelivered, PrintReturned:
		return true
	}
	return false
}

// Left tells whether the parcel has left the lab.
func (s PrintState) Left() bool {
	return s == PrintShipped || s == PrintDelivered || s == PrintReturned
}

// Shipment is a parcel of a printed order.
type Shipment struct {
	Carrier      string `json:"carrier,omitempty"`
	TrackingCode string `json:"tracking_code,omitempty"`
	TrackingURL  string `json:"tracking_url,omitempty"`
}

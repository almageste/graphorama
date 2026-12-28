package memory

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PrintProvider is an in-memory print provider. Any product exists, except “unknown…”.
type PrintProvider struct {
	mu   sync.Mutex
	jobs []*memoryPrint
	// Down makes the provider unreachable; LoseReplies creates the orders but loses the reply.
	Down, LoseReplies bool
	// KeyRefused: the key is no longer valid.
	KeyRefused bool
	// PrintsIn is the country where everything is printed; empty: France.
	PrintsIn string
}

type memoryPrint struct {
	job app.PrintJob
	req app.PrintRequest
}

var _ app.PrintProvider = (*PrintProvider)(nil)

func (p *PrintProvider) Name() string { return "gelato" }

func (p *PrintProvider) up() error {
	switch {
	case p.Down:
		return app.ErrPrintUnavailable
	case p.KeyRefused:
		return app.ErrPrintKey
	}
	return nil
}

func (p *PrintProvider) Check(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.up()
}

func (p *PrintProvider) CheckProduct(_ context.Context, product string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.up(); err != nil {
		return err
	}
	if product == "" || strings.HasPrefix(product, "unknown") {
		return app.ErrPrintProduct
	}
	return nil
}

func (p *PrintProvider) Countries(_ context.Context, req app.PrintRequest) (map[string]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.up(); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, it := range req.Items {
		if strings.HasPrefix(it.Product, "unknown") || it.Product == "" {
			return nil, app.ErrPrintRefused
		}
		out[it.Reference] = cmp.Or(p.PrintsIn, "FR")
	}
	return out, nil
}

func (p *PrintProvider) Create(_ context.Context, req app.PrintRequest) (app.PrintJob, error) {
	var bad []string
	for _, f := range []struct{ name, value string }{{"name", req.Shipping.Name}, {"line1", req.Shipping.Line1}, {"city", req.Shipping.City},
		{"country", req.Shipping.Country}, {"email", req.Email}} {
		if f.value == "" || utf8.RuneCountInString(f.value) > 100 {
			bad = append(bad, f.name)
		}
	}
	if len(bad) > 0 {
		return app.PrintJob{}, &app.PrintAddressError{Fields: bad}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.up(); err != nil {
		return app.PrintJob{}, err
	}
	for _, it := range req.Items {
		if strings.HasPrefix(it.Product, "unknown") || it.Product == "" || it.Quantity < 1 || it.FileURL == "" {
			return app.PrintJob{}, app.ErrPrintRefused
		}
	}
	if len(req.Items) == 0 {
		return app.PrintJob{}, app.ErrPrintRefused
	}
	m := &memoryPrint{req: req, job: app.PrintJob{Ref: fmt.Sprintf("print-%d", len(p.jobs)+1), Reference: req.Reference, State: domain.PrintReceived}}
	if req.Draft {
		m.job.State = domain.PrintDraft
	}
	m.job.ProviderState = string(m.job.State)
	p.jobs = append(p.jobs, m)
	if p.LoseReplies {
		return app.PrintJob{}, app.ErrPrintUnavailable
	}
	return m.job, nil
}

// find returns an order that is neither deleted nor, by reference, cancelled.
func (p *PrintProvider) find(match func(app.PrintJob) bool) (*memoryPrint, error) {
	if err := p.up(); err != nil {
		return nil, err
	}
	for _, m := range p.jobs {
		if m.job.Ref != "" && match(m.job) {
			return m, nil
		}
	}
	return nil, app.ErrPrintJobNotFound
}

func (p *PrintProvider) byRef(ref string) (*memoryPrint, error) {
	return p.find(func(j app.PrintJob) bool { return j.Ref == ref })
}

func (m *memoryPrint) copy() app.PrintJob {
	j := m.job
	j.Shipments = slices.Clone(j.Shipments)
	return j
}

func (p *PrintProvider) FindByReference(_ context.Context, reference string) (app.PrintJob, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, err := p.find(func(j app.PrintJob) bool { return j.Reference == reference && j.State != domain.PrintCancelled })
	if err != nil {
		return app.PrintJob{}, err
	}
	return m.copy(), nil
}

func (p *PrintProvider) Get(_ context.Context, ref string) (app.PrintJob, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, err := p.byRef(ref)
	if err != nil {
		return app.PrintJob{}, err
	}
	return m.copy(), nil
}

func (p *PrintProvider) Confirm(_ context.Context, ref string, files map[string]string) (app.PrintJob, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, err := p.byRef(ref)
	if err != nil {
		return app.PrintJob{}, err
	}
	if m.job.State != domain.PrintDraft {
		return app.PrintJob{}, app.ErrPrintTooLate
	}
	m.req.Items = slices.Clone(m.req.Items)
	for i, it := range m.req.Items {
		if u := files[it.Reference]; u != "" {
			m.req.Items[i].FileURL = u
		}
	}
	m.job.State, m.job.ProviderState = domain.PrintReceived, string(domain.PrintReceived)
	return m.copy(), nil
}

func (p *PrintProvider) Cancel(_ context.Context, ref string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, err := p.byRef(ref)
	if err != nil {
		return err
	}
	switch m.job.State {
	case domain.PrintDraft:
		m.job.Ref = "" // deleted
	case domain.PrintInProduction, domain.PrintShipped, domain.PrintDelivered, domain.PrintReturned:
		return app.ErrPrintTooLate
	default:
		m.job.State = domain.PrintCancelled
	}
	return nil
}

// Requests returns the orders received (for tests).
func (p *PrintProvider) Requests() []app.PrintRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []app.PrintRequest
	for _, m := range p.jobs {
		out = append(out, m.req)
	}
	return out
}

// Advance changes the state of an order, as the provider would.
func (p *PrintProvider) Advance(ref string, state domain.PrintState, shipments ...domain.Shipment) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.jobs {
		if m.job.Ref == ref {
			m.job.State, m.job.ProviderState, m.job.Shipments = state, string(state), shipments
		}
	}
}

// Notify returns the signed notification of an order; an empty reference: an unrelated event.
func (p *PrintProvider) Notify(ref string) (payload []byte, signature string) {
	payload, _ = json.Marshal(map[string]string{"order": ref})
	return payload, Sign(payload)
}

func (p *PrintProvider) ParseWebhook(payload []byte, signature string) (string, error) {
	if signature != Sign(payload) {
		return "", app.ErrInvalidWebhook
	}
	var ev struct{ Order string }
	if err := json.Unmarshal(payload, &ev); err != nil {
		return "", app.ErrUnexpectedPrint
	}
	return ev.Order, nil
}

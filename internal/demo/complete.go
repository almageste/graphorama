package demo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Complete upgrades a demo installed by an earlier version: dummy print files of the photos for
// sale (F-33) and made-up orders (F-35), if missing. Only demo photos (hash “demo-…”) are touched:
// real content is never changed. It returns the number of items added.
func Complete(ctx context.Context, d Deps, p domain.Portfolio) (int, error) {
	photos, err := d.Photos.ListAll(ctx, p.ID)
	if err != nil {
		return 0, err
	}
	added := 0
	var forSale []domain.PhotoID
	for _, ph := range photos {
		if !strings.HasPrefix(ph.SourceHash, "demo-") || ph.Status != domain.PhotoPublished {
			continue
		}
		products, err := d.Photos.ProductIDsOf(ctx, p.ID, ph.ID)
		if err != nil {
			return added, err
		}
		if len(products) == 0 {
			continue
		}
		if ph.PrintKey == "" && d.PrintFiles != nil {
			sizes := ph.WebSizes()
			if len(sizes) == 0 {
				continue
			}
			body, err := d.Files.Get(ctx, domain.WebKey(ph.WebKeyPrefix, slices.Max(sizes)))
			if errors.Is(err, app.ErrFileNotFound) {
				continue
			}
			if err != nil {
				return added, err
			}
			ph.PrintKey = fmt.Sprintf("%s/%s/print.jpg", p.ID, ph.ID)
			if err := d.PrintFiles.Put(ctx, ph.PrintKey, body, app.PutOptions{ContentType: "image/jpeg"}); err != nil {
				return added, err
			}
			if err := d.Photos.Save(ctx, ph); err != nil {
				return added, err
			}
			added++
		}
		forSale = append(forSale, ph.ID)
	}
	if d.Orders == nil || len(forSale) == 0 {
		return added, nil
	}
	existing, err := d.Orders.List(ctx, p.ID)
	if err != nil || len(existing) > 0 {
		return added, err
	}
	all, err := d.Products.List(ctx, p.ID)
	if err != nil {
		return added, err
	}
	var ids []domain.ProductID
	var prices []int
	for _, pr := range all {
		if pr.Active {
			ids = append(ids, pr.ID)
			prices = append(prices, pr.PriceCents)
		}
	}
	slices.Reverse(forSale) // ListAll: newest first
	if err := d.seedOrders(ctx, p, forSale, ids, prices); err != nil {
		return added, err
	}
	if len(ids) > 0 {
		added += len(demoOrders)
	}
	return added, nil
}

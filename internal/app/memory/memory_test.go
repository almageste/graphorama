package memory_test

import (
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/contracttest"
)

func TestContracts(t *testing.T) {
	t.Run("PortfolioRepository", func(t *testing.T) {
		contracttest.PortfolioRepository(t, func(*testing.T) app.PortfolioRepository { return &memory.PortfolioRepository{} })
	})
	t.Run("PublicFileStore", func(t *testing.T) {
		contracttest.PublicFileStore(t, func(*testing.T) app.PublicFileStore { return &memory.PublicFileStore{} })
	})
	t.Run("PrivateFileStore", func(t *testing.T) {
		contracttest.PrivateFileStore(t, func(*testing.T) app.PrivateFileStore { return &memory.PrivateFileStore{} })
	})
}

func TestGalleryContract(t *testing.T) {
	contracttest.Gallery(t, func(*testing.T) contracttest.GalleryRepos {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products}
	})
}

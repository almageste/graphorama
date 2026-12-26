package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // logos may be JPEG files
	"image/png"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

var (
	ErrLogoNotFound = errors.New("logo not found")
	// ErrUnreadableLogo: neither PNG nor JPEG, or a damaged file.
	ErrUnreadableLogo = errors.New("unreadable logo")
	// ErrLogoTooLarge: too many pixels to be decoded by a small server.
	ErrLogoTooLarge = errors.New("logo with too many pixels")
)

const (
	// MaxLogoWidth and MaxLogoHeight bound the stored picture: the largest size on the site, on a
	// screen with two dots per pixel, with some margin.
	MaxLogoWidth  = 800
	MaxLogoHeight = 240
	// IconSide bounds the icon of a site: enough for the home screen of a phone, light enough for
	// each visitor to load it.
	IconSide = 192
	// maxLogoPixels bounds the memory taken by the decoding (16 MB).
	maxLogoPixels = 4_000_000
	// logoGrace keeps the replaced logos for a while: “undo” may bring one back.
	logoGrace = 24 * time.Hour
)

// LogoFile is a stored logo, always a PNG re-encoded by the server.
type LogoFile struct {
	Logo      domain.Logo
	PNG       []byte
	CreatedAt time.Time
}

// PrepareLogo decodes a PNG or JPEG file, reduces it if needed and encodes it again: the stored
// file holds nothing but pixels, no metadata.
func PrepareLogo(data []byte) ([]byte, int, int, error) {
	img, err := decodePicture(data)
	if err != nil {
		return nil, 0, 0, err
	}
	small := shrink(img, MaxLogoWidth, MaxLogoHeight)
	content, err := encodePicture(small)
	if err != nil {
		return nil, 0, 0, err
	}
	return content, small.Bounds().Dx(), small.Bounds().Dy(), nil
}

// PrepareIcon does the same for the icon of a site, always square: a picture that is not gets
// transparent margins. It returns the side.
func PrepareIcon(data []byte) ([]byte, int, error) {
	img, err := decodePicture(data)
	if err != nil {
		return nil, 0, err
	}
	small := shrink(img, IconSide, IconSide)
	w, h := small.Bounds().Dx(), small.Bounds().Dy()
	side := max(w, h)
	square := image.NewNRGBA(image.Rect(0, 0, side, side))
	at := image.Pt((side-w)/2, (side-h)/2)
	draw.Draw(square, small.Bounds().Add(at), small, image.Point{}, draw.Src)
	content, err := encodePicture(square)
	return content, side, err
}

func decodePicture(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadableLogo, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, ErrUnreadableLogo
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxLogoPixels {
		return nil, fmt.Errorf("%d × %d: %w", cfg.Width, cfg.Height, ErrLogoTooLarge)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadableLogo, err)
	}
	return img, nil
}

func encodePicture(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img)
	return out.Bytes(), err
}

// shrink reduces a picture to fit in w × h, proportions kept, by averaging the pixels that each new
// pixel covers. A smaller picture is only copied.
func shrink(src image.Image, w, h int) *image.NRGBA {
	b := src.Bounds()
	in := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy())) // premultiplied: transparent pixels weigh nothing
	draw.Draw(in, in.Bounds(), src, b.Min, draw.Src)
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh
	if dw > w {
		dw, dh = w, sh*w/sw
	}
	if dh > h {
		dw, dh = sw*h/sh, h
	}
	dw, dh = max(dw, 1), max(dh, 1)
	out := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := y*sh/dh, max((y+1)*sh/dh, y*sh/dh+1)
		for x := range dw {
			x0, x1 := x*sw/dw, max((x+1)*sw/dw, x*sw/dw+1)
			var sum [4]int
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					p := in.Pix[in.PixOffset(xx, yy):]
					for i := range sum {
						sum[i] += int(p[i])
					}
				}
			}
			n := (x1 - x0) * (y1 - y0)
			out.Set(x, y, color.RGBA{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n), uint8(sum[3] / n)})
		}
	}
	return out
}

// UploadLogo stores a logo and shows it in the draft (F-67).
func (uc EditAppearance) UploadLogo(ctx context.Context, pid domain.PortfolioID, data []byte) (AppearanceState, error) {
	content, w, h, err := PrepareLogo(data)
	if err != nil {
		return AppearanceState{}, err
	}
	return uc.addPicture(ctx, pid, LogoFile{Logo: domain.Logo{Width: w, Height: h}, PNG: content}, func(a *domain.Appearance, l domain.Logo) {
		a.Header, a.Logo = domain.HeaderLogo, l
	})
}

// UploadIcon stores the icon of the site and shows it in the draft (F-67).
func (uc EditAppearance) UploadIcon(ctx context.Context, pid domain.PortfolioID, data []byte) (AppearanceState, error) {
	content, side, err := PrepareIcon(data)
	if err != nil {
		return AppearanceState{}, err
	}
	return uc.addPicture(ctx, pid, LogoFile{Logo: domain.Logo{Width: side, Height: side}, PNG: content}, func(a *domain.Appearance, l domain.Logo) {
		a.Icon = l
	})
}

// addPicture stores a prepared picture, sets it in the draft and erases the pictures that are no
// longer used.
func (uc EditAppearance) addPicture(ctx context.Context, pid domain.PortfolioID, f LogoFile, set func(*domain.Appearance, domain.Logo)) (AppearanceState, error) {
	f.Logo.ID, f.CreatedAt = domain.LogoID(uc.IDs.NewID()), uc.Clock.Now()
	if err := uc.Logos.Save(ctx, pid, f); err != nil {
		return AppearanceState{}, err
	}
	st, err := uc.State(ctx, pid)
	if err != nil {
		return AppearanceState{}, err
	}
	a := st.Draft.Appearance()
	set(&a, f.Logo)
	if st, _, err = uc.SaveDraft(ctx, pid, a); err != nil {
		return AppearanceState{}, err
	}
	v, err := uc.Versions.Versions(ctx, pid)
	if err != nil {
		return AppearanceState{}, err
	}
	draft, online := st.Draft.Settings, st.Published.Settings
	keep := []domain.LogoID{draft.Logo.ID, draft.Icon.ID, online.Logo.ID, online.Icon.ID}
	if v.Previous != nil {
		keep = append(keep, v.Previous.Logo.ID, v.Previous.Icon.ID)
	}
	return st, uc.Logos.DeleteUnused(ctx, pid, keep, f.CreatedAt.Add(-logoGrace))
}

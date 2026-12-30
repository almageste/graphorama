package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Master folders and record of where the photos come from (F-86, F-87).

const (
	mastersPath   = "/api/masters"
	sourceSuffix  = "/source"
	matchesPath   = "/api/photos/matches"
	sourcesPath   = "/api/sources"
	locationsPath = sourcesPath + "/locations"
)

// sourceError tells apart what the server does not know: the route (older server), the master
// folder, the record or the photo.
func sourceError(message string, other error) error {
	for _, err := range []error{app.ErrMasterNotFound, app.ErrNoSource, app.ErrPhotoNotFound} {
		if strings.HasSuffix(message, err.Error()) {
			return err
		}
	}
	if message == "unknown route" {
		return app.ErrSourcesUnsupported
	}
	return other
}

func (c *Client) Masters(ctx context.Context) ([]app.MasterUsage, error) {
	var out struct {
		Masters []struct {
			ID        domain.MasterFolderID `json:"id"`
			Name      string                `json:"name"`
			Photos    int                   `json:"photos"`
			CreatedAt time.Time             `json:"created_at"`
		} `json:"masters"`
	}
	if err := c.do(ctx, http.MethodGet, mastersPath, nil, &out); err != nil {
		return nil, err
	}
	list := make([]app.MasterUsage, 0, len(out.Masters))
	for _, m := range out.Masters {
		list = append(list, app.MasterUsage{Master: domain.MasterFolder{ID: m.ID, Name: m.Name, CreatedAt: m.CreatedAt}, Photos: m.Photos})
	}
	return list, nil
}

func (c *Client) SaveMaster(ctx context.Context, id domain.MasterFolderID, name string) error {
	return c.do(ctx, http.MethodPut, mastersPath+"/"+url.PathEscape(string(id)), map[string]string{"name": name}, nil)
}

func (c *Client) DeleteMaster(ctx context.Context, id domain.MasterFolderID) error {
	return c.do(ctx, http.MethodDelete, mastersPath+"/"+url.PathEscape(string(id)), nil, nil)
}

type sourceLocation struct {
	Kind       domain.SourceKind     `json:"kind"`
	Master     domain.MasterFolderID `json:"master,omitempty"`
	MasterName string                `json:"master_name,omitempty"`
	Path       string                `json:"path"`
	CheckedAt  *time.Time            `json:"checked_at,omitempty"`
	Checked    bool                  `json:"checked,omitempty"`
}

type photoSource struct {
	ExportDigest   string           `json:"export_digest"`
	OriginalDigest string           `json:"original_digest"`
	SpecDigest     string           `json:"spec_digest,omitempty"`
	PushedAt       *time.Time       `json:"pushed_at,omitempty"`
	Locations      []sourceLocation `json:"locations"`
}

func (c *Client) RecordSource(ctx context.Context, ref string, s domain.PhotoSource) error {
	p, err := photoPath(ref)
	if err != nil {
		return err
	}
	in := photoSource{ExportDigest: s.ExportDigest, OriginalDigest: s.OriginalDigest, SpecDigest: s.SpecDigest}
	if !s.PushedAt.IsZero() {
		in.PushedAt = &s.PushedAt
	}
	for _, l := range s.Locations {
		loc := sourceLocation{Kind: l.Kind, Master: l.Master, Path: l.Path}
		if !l.CheckedAt.IsZero() {
			loc.CheckedAt = &l.CheckedAt
		}
		in.Locations = append(in.Locations, loc)
	}
	return c.do(ctx, http.MethodPut, p+sourceSuffix, in, nil)
}

// correctionSize bounds the body of a request, well under the limit of the server (1 MiB).
const correctionSize = 256 << 10

func (c *Client) CorrectSources(ctx context.Context, list []domain.PhotoSource) (map[domain.PhotoID]error, error) {
	failed := map[domain.PhotoID]error{}
	var batch []json.RawMessage
	size := 0
	send := func() error {
		if len(batch) == 0 {
			return nil
		}
		var out struct {
			Errors map[domain.PhotoID]string `json:"errors"`
		}
		if err := c.do(ctx, http.MethodPut, locationsPath, map[string]any{"photos": batch}, &out); err != nil {
			return err
		}
		for id, msg := range out.Errors {
			failed[id] = correctionError(msg)
		}
		batch, size = nil, 0
		return nil
	}
	for _, s := range list {
		in := struct {
			Photo domain.PhotoID `json:"photo"`
			photoSource
		}{s.PhotoID, photoSource{ExportDigest: s.ExportDigest, OriginalDigest: s.OriginalDigest, SpecDigest: s.SpecDigest, Locations: []sourceLocation{}}}
		for _, l := range s.Locations {
			in.Locations = append(in.Locations, sourceLocation{Kind: l.Kind, Master: l.Master, Path: l.Path, Checked: !l.CheckedAt.IsZero()})
		}
		b, err := json.Marshal(in)
		if err != nil {
			return failed, err
		}
		if size+len(b) > correctionSize {
			if err := send(); err != nil {
				return failed, err
			}
		}
		batch, size = append(batch, b), size+len(b)
	}
	return failed, send()
}

func correctionError(msg string) error {
	for _, err := range []error{app.ErrSourceChanged, app.ErrPhotoNotFound, app.ErrMasterNotFound, domain.ErrInvalidSource} {
		if strings.HasSuffix(msg, err.Error()) {
			return serverError{msg: msg, err: err}
		}
	}
	return errors.New(msg)
}

func (c *Client) ListSources(ctx context.Context, checkFiles bool) ([]app.RemoteSource, error) {
	var out struct {
		Photos []struct {
			Photo        apiPhoto     `json:"photo"`
			Products     []string     `json:"products"`
			Source       *photoSource `json:"source"`
			FilesMissing bool         `json:"files_missing"`
		} `json:"photos"`
	}
	path := sourcesPath
	if checkFiles {
		path += "?files=1"
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	list := make([]app.RemoteSource, 0, len(out.Photos))
	for _, x := range out.Photos {
		rs := app.RemoteSource{Photo: x.Photo.remote(), CaptionMD: x.Photo.CaptionMD, SourceDigest: x.Photo.SourceDigest, TakenAt: x.Photo.TakenAt,
			Camera: x.Photo.Technical.Camera, Products: x.Products, FilesMissing: x.FilesMissing}
		if x.Source != nil {
			s := domain.PhotoSource{PhotoID: domain.PhotoID(x.Photo.ID), ExportDigest: x.Source.ExportDigest, OriginalDigest: x.Source.OriginalDigest, SpecDigest: x.Source.SpecDigest}
			if x.Source.PushedAt != nil {
				s.PushedAt = *x.Source.PushedAt
			}
			for _, l := range x.Source.Locations {
				loc := domain.SourceLocation{Kind: l.Kind, Master: l.Master, Path: l.Path}
				if l.CheckedAt != nil {
					loc.CheckedAt = *l.CheckedAt
				}
				s.Locations = append(s.Locations, loc)
			}
			rs.Source = &s
		}
		list = append(list, rs)
	}
	return list, nil
}

func (c *Client) FindSource(ctx context.Context, ref string) (app.RemotePhoto, app.SourceDetails, error) {
	p, err := photoPath(ref)
	if err != nil {
		return app.RemotePhoto{}, app.SourceDetails{}, err
	}
	var out struct {
		Photo  apiPhoto    `json:"photo"`
		Source photoSource `json:"source"`
	}
	if err := c.do(ctx, http.MethodGet, p+sourceSuffix, nil, &out); err != nil {
		return app.RemotePhoto{}, app.SourceDetails{}, err
	}
	d := app.SourceDetails{PhotoSource: domain.PhotoSource{PhotoID: domain.PhotoID(out.Photo.ID),
		ExportDigest: out.Source.ExportDigest, OriginalDigest: out.Source.OriginalDigest}}
	if out.Source.PushedAt != nil {
		d.PushedAt = *out.Source.PushedAt
	}
	for _, l := range out.Source.Locations {
		n := app.NamedLocation{SourceLocation: domain.SourceLocation{Kind: l.Kind, Master: l.Master, Path: l.Path}, MasterName: l.MasterName}
		if l.CheckedAt != nil {
			n.CheckedAt = *l.CheckedAt
		}
		d.Locations = append(d.Locations, n.SourceLocation)
		if l.Kind == domain.SourceOriginal {
			d.Originals = append(d.Originals, n)
		} else {
			d.Exports = append(d.Exports, n)
		}
	}
	return out.Photo.remote(), d, nil
}

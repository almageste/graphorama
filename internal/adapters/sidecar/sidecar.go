// Package sidecar reads the YAML description file placed next to an exported photo (F-20).
//
//	id: autumn-lake-2026          # stable identity (F-24), optional
//	title: Autumn Lake
//	caption: Morning mist over the **lake**.
//	tags: [lake, autumn, mist]
//	series: [Alps, Forests]       # or just one: series: Alps
//	products: [A4 print]          # sizes for sale (catalog of the portfolio)
//	featured: true
//	hidden: false
//	original: ../P1010234.RW2     # optional: otherwise looked for next to the export
package sidecar

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/almageste/graphorama/internal/app"
)

// stringList accepts a single string or a list.
type stringList []string

func (l *stringList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			*l = nil
			return nil
		}
		*l = stringList{n.Value}
		return nil
	case yaml.SequenceNode:
		var out []string
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: text expected in the list", c.Line)
			}
			out = append(out, c.Value)
		}
		*l = out
		return nil
	}
	return fmt.Errorf("line %d: text or list expected", n.Line)
}

type file struct {
	ID        string     `yaml:"id"`
	Slug      string     `yaml:"slug"`
	Title     string     `yaml:"title"`
	Caption   string     `yaml:"caption"`
	Tags      stringList `yaml:"tags"`
	Series    stringList `yaml:"series"`
	Products  stringList `yaml:"products"`
	Featured  *bool      `yaml:"featured"`
	Hidden    bool       `yaml:"hidden"`
	Original  stringList `yaml:"original"`
	Originals stringList `yaml:"originals"`
}

// MaxSize bounds the size of a description file.
const MaxSize = 64 << 10

// Parse reads a description file. An unknown key is an error: a typo (“tag:” for “tags:”) must not
// go unnoticed.
func Parse(data []byte) (app.PhotoSpec, error) {
	if len(data) > MaxSize {
		return app.PhotoSpec{}, fmt.Errorf("more than %d KiB: %w", MaxSize>>10, app.ErrInvalidSpec)
	}
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return app.PhotoSpec{}, fmt.Errorf("%w: %s", app.ErrInvalidSpec, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	return app.PhotoSpec{
		ID: strings.TrimSpace(f.ID), Slug: strings.TrimSpace(f.Slug), Title: strings.TrimSpace(f.Title),
		CaptionMD: strings.TrimSpace(f.Caption), Tags: clean(f.Tags), Series: clean(f.Series), Products: clean(f.Products),
		Featured: f.Featured, Hidden: f.Hidden, Originals: clean(append(f.Original, f.Originals...)),
	}, nil
}

func clean(in []string) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Package markdown converts the texts entered in Markdown (captions, descriptions, “About” pages)
// into safe HTML, with goldmark (CommonMark, MIT license). Raw HTML is escaped and dangerous links
// (javascript:…) are removed.
package markdown

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type Renderer struct{ md goldmark.Markdown }

func New() Renderer {
	// No WithUnsafe option: goldmark then replaces raw HTML with a comment.
	return Renderer{md: goldmark.New(
		goldmark.WithExtensions(extension.Linkify, extension.Strikethrough),
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(shiftHeadings{}, 100))),
	)}
}

// ToHTML returns the HTML of a Markdown text.
func (r Renderer) ToHTML(source string) (string, error) {
	var buf bytes.Buffer
	if err := r.md.Convert([]byte(source), &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// shiftHeadings shifts the headings so that the highest one is an <h2>: the page already has its
// single <h1>, the entered text must not add a second one (accessibility), and the hierarchy stays
// continuous (“##” alone gives <h2>, “#” then “##” give <h2> then <h3>).
type shiftHeadings struct{}

func (shiftHeadings) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	top := 7
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering {
			top = min(top, h.Level)
		}
		return ast.WalkContinue, nil
	})
	if top >= 2 {
		return
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Level < 6 {
			h.Level++
		}
		return ast.WalkContinue, nil
	})
}

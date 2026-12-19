// Package openai queries a vision model through the OpenAI-compatible “chat completions” API:
// Scaleway Generative APIs by default (hosted in France), local Ollama, or any compatible provider
// (F-27, S-09). Standard library only.
package openai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

const (
	// DefaultBaseURL is the Scaleway Generative APIs endpoint (Paris).
	DefaultBaseURL = "https://api.scaleway.ai/v1"
	// DefaultModel: Mistral vision model served by Scaleway, with structured output support.
	DefaultModel = "mistral-small-3.2-24b-instruct-2506"
)

// Options configures the provider.
type Options struct {
	BaseURL string
	APIKey  string
	Model   string
	// Provider names the provider in the suggestions; empty: inferred from the address.
	Provider   string
	HTTPClient *http.Client
}

// Suggester calls the model.
type Suggester struct {
	endpoint, key, model, provider string
	http                           *http.Client
}

var _ app.TagSuggester = (*Suggester)(nil)

// New checks the configuration: https required outside the local machine, and key required outside
// the local machine (Ollama does not ask for one).
func New(o Options) (*Suggester, error) {
	if o.BaseURL == "" {
		o.BaseURL = DefaultBaseURL
	}
	if o.Model == "" {
		o.Model = DefaultModel
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(o.BaseURL), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("invalid AI provider address %q", o.BaseURL)
	}
	local := isLocal(u.Hostname())
	if u.Scheme == "http" && !local {
		return nil, fmt.Errorf("AI provider address %q: https required outside localhost", o.BaseURL)
	}
	if strings.TrimSpace(o.APIKey) == "" && !local {
		return nil, errors.New("missing AI provider key")
	}
	if o.Provider == "" {
		o.Provider = providerOf(u)
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 2 * time.Minute}
	}
	return &Suggester{endpoint: u.String() + "/chat/completions", key: strings.TrimSpace(o.APIKey), model: o.Model,
		provider: o.Provider, http: o.HTTPClient}, nil
}

func isLocal(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

func providerOf(u *url.URL) string {
	h := u.Hostname()
	switch {
	case strings.HasSuffix(h, "scaleway.ai") || strings.HasSuffix(h, "scw.cloud"):
		return "scaleway"
	case u.Port() == "11434":
		return "ollama"
	}
	return h
}

// schema is the reply format imposed on the model (F-27); the reply is validated again here.
var schema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"tags": map[string]any{
			"type": "array", "minItems": 3, "maxItems": 10,
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"label":      map[string]any{"type": "string"},
					"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
				},
				"required": []string{"label", "confidence"}, "additionalProperties": false,
			},
		},
		"title": map[string]any{"type": "string"},
		"alt":   map[string]any{"type": "string"},
	},
	"required": []string{"tags", "title", "alt"}, "additionalProperties": false,
}

// systemPrompt takes the language of the tags, the title and the alternative text.
const systemPrompt = `You help a photographer sort their photos. For the given image, propose 3 to 10 tags in %[1]s.
Rules:
- Reuse EXACTLY a tag of the existing vocabulary (same spelling) as soon as it describes the image. Only invent a new tag if no existing tag fits.
- A tag is a word or a short phrase: subject, type of landscape, element, mood, light, season. Capital first letter, singular.
- No technical tags (camera, lens, settings), no specific places that the image does not show with certainty.
- confidence: how certain you are, between 0 and 1.
- title: a short, sober title in %[1]s (at most 60 characters).
- alt: an alternative text in %[1]s that describes the image for a blind person (at most 200 characters).
Reply only with the requested JSON object.`

// languageName names the language of the portfolio for the model; French by default, as for the
// rest of the interface (F-55).
func languageName(l domain.Locale) string {
	if l == domain.LocaleEnglish {
		return "English"
	}
	return "French"
}

func userText(req app.SuggestRequest) string {
	vocab, _ := json.Marshal(req.Vocabulary)
	var b strings.Builder
	fmt.Fprintf(&b, "Existing vocabulary of the portfolio: %s\n", vocab)
	if req.FocalMM > 0 {
		fmt.Fprintf(&b, "Focal length: %.0f mm\n", req.FocalMM)
	}
	if req.TakenAt != nil {
		fmt.Fprintf(&b, "Taken on: %s\n", req.TakenAt.Format("2006-01-02"))
	}
	return b.String()
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Suggest sends the image (already reduced and without metadata, S-09) and validates the reply.
func (s *Suggester) Suggest(ctx context.Context, req app.SuggestRequest) (app.Suggestions, error) {
	if len(req.Image) == 0 {
		return app.Suggestions{}, fmt.Errorf("%w: empty image", app.ErrSuggesterUnavailable)
	}
	body, err := json.Marshal(map[string]any{
		"model": s.model,
		"messages": []any{
			map[string]any{"role": "system", "content": fmt.Sprintf(systemPrompt, languageName(req.Locale))},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": userText(req)},
				map[string]any{"type": "image_url", "image_url": map[string]string{
					"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(req.Image)}},
			}},
		},
		"response_format": map[string]any{"type": "json_schema",
			"json_schema": map[string]any{"name": "tags_photo", "strict": true, "schema": schema}},
		"temperature": 0.2,
		"max_tokens":  700,
	})
	if err != nil {
		return app.Suggestions{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return app.Suggestions{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if s.key != "" {
		hr.Header.Set("Authorization", "Bearer "+s.key)
	}
	resp, err := s.http.Do(hr)
	if err != nil {
		if ctx.Err() != nil {
			return app.Suggestions{}, fmt.Errorf("%w: %v", app.ErrSuggesterUnavailable, ctx.Err())
		}
		return app.Suggestions{}, fmt.Errorf("%w: %v", app.ErrSuggesterUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return app.Suggestions{}, fmt.Errorf("%w: %v", app.ErrSuggesterUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		return app.Suggestions{}, fmt.Errorf("%w: %s replied %d %s", app.ErrSuggesterUnavailable, s.provider, resp.StatusCode, errorMessage(data))
	}
	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil || len(cr.Choices) == 0 {
		return app.Suggestions{}, fmt.Errorf("%w: reply without content", app.ErrInvalidSuggestions)
	}
	out, err := parseContent(cr.Choices[0].Message.Content)
	if err != nil {
		return app.Suggestions{}, err
	}
	out.Provider, out.Model = s.provider, s.model
	return out, nil
}

func errorMessage(data []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != nil {
		switch v := e.Error.(type) {
		case string:
			return v
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				return m
			}
		}
	}
	msg := strings.TrimSpace(string(data))
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

// parseContent reads the model's JSON, wrapped in a ```json block if need be.
func parseContent(content string) (app.Suggestions, error) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(strings.TrimSpace(content), "```")
	var raw struct {
		Tags []struct {
			Label      *string  `json:"label"`
			Confidence *float64 `json:"confidence"`
		} `json:"tags"`
		Title string `json:"title"`
		Alt   string `json:"alt"`
	}
	dec := json.NewDecoder(strings.NewReader(content))
	if err := dec.Decode(&raw); err != nil {
		return app.Suggestions{}, fmt.Errorf("%w: %v", app.ErrInvalidSuggestions, err)
	}
	if len(raw.Tags) == 0 {
		return app.Suggestions{}, fmt.Errorf("%w: no tag", app.ErrInvalidSuggestions)
	}
	out := app.Suggestions{Title: raw.Title, Alt: raw.Alt}
	for _, t := range raw.Tags {
		if t.Label == nil || t.Confidence == nil {
			return app.Suggestions{}, fmt.Errorf("%w: tag without a label or a confidence", app.ErrInvalidSuggestions)
		}
		out.Tags = append(out.Tags, app.SuggestedTag{Label: *t.Label, Confidence: *t.Confidence})
	}
	return out, nil
}

package openai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
	"github.com/almageste/graphorama/internal/domain"
)

const goodContent = `{"tags":[{"label":"Lac","confidence":0.92},{"label":"Brume","confidence":0.71},{"label":"Montagne","confidence":0.6}],
"title":"Lac dans la brume","alt":"Un lac calme entouré de montagnes dans la brume du matin."}`

// fakeServer mimics /chat/completions; handle receives the decoded request.
func fakeServer(t *testing.T, handle func(w http.ResponseWriter, body map[string]any)) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		body["_auth"] = r.Header.Get("Authorization")
		body["_done"] = r.Context().Done()
		handle(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func reply(w http.ResponseWriter, content string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "choices": []any{
		map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
}

func newLocal(t *testing.T, url string) *Suggester {
	t.Helper()
	s, err := New(Options{BaseURL: url, APIKey: "test-key", Model: "vision-model", Provider: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestContract(t *testing.T) {
	contracttest.TagSuggester(t, func(t *testing.T, b contracttest.SuggesterBehavior) app.TagSuggester {
		url := fakeServer(t, func(w http.ResponseWriter, body map[string]any) {
			switch b {
			case contracttest.SuggesterFails:
				http.Error(w, `{"error":{"message":"surcharge"}}`, http.StatusServiceUnavailable)
			case contracttest.SuggesterHangs:
				// The client gives up first: wait for the connection to close.
				<-body["_done"].(<-chan struct{})
			default:
				reply(w, goodContent)
			}
		})
		return newLocal(t, url)
	})
}

func TestRequestShape(t *testing.T) {
	var got map[string]any
	url := fakeServer(t, func(w http.ResponseWriter, body map[string]any) {
		got = body
		reply(w, "```json\n"+goodContent+"\n```")
	})
	img := []byte("\xff\xd8jpeg\xff\xd9")
	s, err := newLocal(t, url).Suggest(context.Background(), app.SuggestRequest{Image: img, Vocabulary: []string{"Lac", "Forêt"}, FocalMM: 25})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Tags) != 3 || s.Tags[0].Label != "Lac" || s.Tags[0].Confidence != 0.92 || s.Title != "Lac dans la brume" ||
		s.Provider != "test" || s.Model != "vision-model" {
		t.Errorf("reply: %+v", s)
	}
	if got["model"] != "vision-model" || got["_auth"] != "Bearer test-key" {
		t.Errorf("model or key: %v %v", got["model"], got["_auth"])
	}
	rf := got["response_format"].(map[string]any)
	if rf["type"] != "json_schema" {
		t.Errorf("format: %v", rf)
	}
	raw, err := json.Marshal(got["messages"])
	if err != nil {
		t.Fatal(err)
	}
	msgs := string(raw)
	for _, want := range []string{`Existing vocabulary of the portfolio: [\"Lac\",\"Forêt\"]`, "Focal length: 25 mm",
		"data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img), "Reuse EXACTLY", "3 to 10 tags in French"} {
		if !strings.Contains(msgs, want) {
			t.Errorf("request without %q:\n%s", want, msgs)
		}
	}
	// Tags follow the language of the portfolio (F-55).
	if _, err := newLocal(t, url).Suggest(context.Background(), app.SuggestRequest{Image: img, Locale: domain.LocaleEnglish}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(got["messages"]); !strings.Contains(string(raw), "3 to 10 tags in English") {
		t.Errorf("request in another language: %s", raw)
	}
}

func TestInvalidResponses(t *testing.T) {
	for name, content := range map[string]string{
		"not JSON":           "Here are some tags: lake, mist",
		"without tags":       `{"tags":[],"title":"","alt":""}`,
		"without confidence": `{"tags":[{"label":"Lac"}],"title":"","alt":""}`,
	} {
		url := fakeServer(t, func(w http.ResponseWriter, _ map[string]any) { reply(w, content) })
		if _, err := newLocal(t, url).Suggest(context.Background(), app.SuggestRequest{Image: []byte("x")}); !errors.Is(err, app.ErrInvalidSuggestions) {
			t.Errorf("%s: %v", name, err)
		}
	}
	url := fakeServer(t, func(w http.ResponseWriter, _ map[string]any) {
		http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
	})
	_, err := newLocal(t, url).Suggest(context.Background(), app.SuggestRequest{Image: []byte("x")})
	if !errors.Is(err, app.ErrSuggesterUnavailable) || !strings.Contains(err.Error(), "invalid key") {
		t.Errorf("401: %v", err)
	}
}

func TestNewChecksConfiguration(t *testing.T) {
	for _, tc := range []struct {
		o        Options
		ok       bool
		provider string
	}{
		{Options{APIKey: "k"}, true, "scaleway"},
		{Options{}, false, ""},
		{Options{BaseURL: "http://localhost:11434/v1", Model: "qwen2.5vl"}, true, "ollama"},
		{Options{BaseURL: "http://ia.example/v1", APIKey: "k"}, false, ""},
		{Options{BaseURL: "https://ia.example/v1", APIKey: "k"}, true, "ia.example"},
	} {
		s, err := New(tc.o)
		if (err == nil) != tc.ok || (err == nil && s.provider != tc.provider) {
			t.Errorf("%+v: %v", tc.o, err)
		}
	}
}

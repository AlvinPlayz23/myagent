package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func newTestWebSearch(t *testing.T, handler http.HandlerFunc, opts WebSearchOptions) *WebSearchTool {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	opts.BaseURL = srv.URL
	if opts.Client == nil {
		opts.Client = srv.Client()
	}
	tool, err := NewWebSearchTool(opts)
	if err != nil {
		t.Fatalf("NewWebSearchTool: %v", err)
	}
	return tool
}

func webSearchJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestWebSearchToolKeylessRequestAndFormatting(t *testing.T) {
	// A real key may be present in the developer's environment; keyless mode
	// must be tested with that source removed.
	t.Setenv(webSearchAPIKeyEnv, "")
	var called atomic.Bool
	var got tavilySearchRequest
	tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
		called.Store(true)
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if value := r.Header.Get("X-Tavily-Access-Mode"); value != "keyless" {
			t.Errorf("access mode = %q, want keyless", value)
		}
		if value := r.Header.Get("Authorization"); value != "" {
			t.Errorf("Authorization = %q, want empty in keyless mode", value)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		webSearchJSON(w, `{"results":[`+
			`{"title":"Go 1.26","url":"https://go.dev","content":"Release notes"},`+
			`{"title":"","url":"https://example.com","content":""}`+
			`]}`)
	}, WebSearchOptions{})

	res, err := tool.Execute(context.Background(), "", map[string]any{"query": "latest go release"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !called.Load() {
		t.Fatal("search endpoint was not called")
	}
	if got.Query != "latest go release" || got.SearchDepth != "basic" || got.ChunksPerSource != 3 || got.MaxResults != webSearchMaxResults {
		t.Fatalf("request body = %+v", got)
	}

	text := res.Content[0].Text
	for _, want := range []string{"## [Go 1.26](https://go.dev)", "Release notes", "## [https://example.com](https://example.com)"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
	details, ok := res.Details.(WebSearchDetails)
	if !ok {
		t.Fatalf("details = %T, want WebSearchDetails", res.Details)
	}
	if details.Provider != WebSearchProviderTavily || len(details.Results) != 2 {
		t.Fatalf("details = %+v", details)
	}
	if details.Results[0].URL != "https://go.dev" || details.Results[0].Title != "Go 1.26" {
		t.Fatalf("first result = %+v", details.Results[0])
	}
}

func TestWebSearchToolUsesConfiguredAPIKey(t *testing.T) {
	// The config value must win over the environment variable.
	t.Setenv(webSearchAPIKeyEnv, "tvly-env")
	var keyless, authorization string
	tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
		keyless = r.Header.Get("X-Tavily-Access-Mode")
		authorization = r.Header.Get("Authorization")
		webSearchJSON(w, `{"results":[]}`)
	}, WebSearchOptions{APIKey: "tvly-config"})

	if _, err := tool.Execute(context.Background(), "", map[string]any{"query": "q"}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if authorization != "Bearer tvly-config" || keyless != "" {
		t.Fatalf("headers = (keyless %q, auth %q), want keyed", keyless, authorization)
	}
}

func TestWebSearchToolUsesEnvironmentAPIKey(t *testing.T) {
	t.Setenv(webSearchAPIKeyEnv, "tvly-env")
	var authorization string
	tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		webSearchJSON(w, `{"results":[]}`)
	}, WebSearchOptions{})

	if _, err := tool.Execute(context.Background(), "", map[string]any{"query": "q"}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if authorization != "Bearer tvly-env" {
		t.Fatalf("Authorization = %q, want Bearer tvly-env", authorization)
	}
}

func TestWebSearchToolEmptyResults(t *testing.T) {
	tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
		webSearchJSON(w, `{"results":[]}`)
	}, WebSearchOptions{})

	res, err := tool.Execute(context.Background(), "", map[string]any{"query": "nothing"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := res.Content[0].Text; got != WebSearchNoResults {
		t.Fatalf("output = %q, want %q", got, WebSearchNoResults)
	}
}

func TestWebSearchToolHTTPErrors(t *testing.T) {
	cases := []struct {
		status int
		want   string
	}{
		{http.StatusUnauthorized, "authentication failed (HTTP 401)"},
		{http.StatusTooManyRequests, "rate limited (HTTP 429)"},
		{http.StatusInternalServerError, "request failed (HTTP 500)"},
	}
	for _, tc := range cases {
		tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
		}, WebSearchOptions{})
		_, err := tool.Execute(context.Background(), "", map[string]any{"query": "q"})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("status %d: error = %v, want %q", tc.status, err, tc.want)
		}
	}
}

func TestWebSearchToolValidatesQuery(t *testing.T) {
	tool, err := NewWebSearchTool(WebSearchOptions{})
	if err != nil {
		t.Fatalf("NewWebSearchTool: %v", err)
	}
	for _, args := range []map[string]any{nil, {"query": ""}, {"query": "   "}} {
		if _, err := tool.Execute(context.Background(), "", args); err == nil || !strings.Contains(err.Error(), "missing required 'query'") {
			t.Errorf("Execute(%v) error = %v, want missing query", args, err)
		}
	}
}

func TestWebSearchToolRespectsCancellation(t *testing.T) {
	tool, err := NewWebSearchTool(WebSearchOptions{})
	if err != nil {
		t.Fatalf("NewWebSearchTool: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tool.Execute(ctx, "", map[string]any{"query": "q"}); err == nil || !strings.Contains(err.Error(), "Operation aborted") {
		t.Fatalf("error = %v, want Operation aborted", err)
	}
}

func TestWebSearchToolCapsContentAndResponse(t *testing.T) {
	t.Run("content", func(t *testing.T) {
		tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
			content := strings.Repeat("长", webSearchMaxContentRunes+50)
			webSearchJSON(w, `{"results":[{"title":"long","url":"https://example.com","content":"`+content+`"}]}`)
		}, WebSearchOptions{})
		res, err := tool.Execute(context.Background(), "", map[string]any{"query": "q"})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if n := utf8.RuneCountInString(res.Content[0].Text); n > webSearchMaxContentRunes+120 {
			t.Fatalf("output runes = %d, want capped near %d", n, webSearchMaxContentRunes)
		}
		if !strings.HasSuffix(res.Content[0].Text, "…") {
			t.Fatal("truncated content has no ellipsis")
		}
	})

	t.Run("response", func(t *testing.T) {
		tool := newTestWebSearch(t, func(w http.ResponseWriter, r *http.Request) {
			webSearchJSON(w, `{"results":`+strings.Repeat("x", webSearchMaxResponseSize)+`}`)
		}, WebSearchOptions{})
		_, err := tool.Execute(context.Background(), "", map[string]any{"query": "q"})
		if err == nil || !strings.Contains(err.Error(), "exceeded") {
			t.Fatalf("error = %v, want response size error", err)
		}
	})
}

func TestNewWebSearchToolRejectsUnknownProvider(t *testing.T) {
	if _, err := NewWebSearchTool(WebSearchOptions{Provider: "bing"}); err == nil || !strings.Contains(err.Error(), "unsupported provider") {
		t.Fatalf("error = %v, want unsupported provider", err)
	}
}

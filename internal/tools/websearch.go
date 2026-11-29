package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

// Web search bounds. The result count matches opencode's websearch tool.
const (
	WebSearchProviderTavily = "tavily"

	webSearchEndpoint        = "https://api.tavily.com/search"
	webSearchTimeout         = 25 * time.Second
	webSearchMaxResults      = 8
	webSearchMaxResponseSize = 1 << 20 // 1MB
	webSearchMaxContentRunes = 2000
	webSearchAPIKeyEnv       = "TAVILY_API_KEY"
)

// WebSearchNoResults is the model-facing output when a search succeeds but
// returns nothing useful.
const WebSearchNoResults = "No search results found. Please try a different query."

// WebSearchOptions configures the optional web search tool.
type WebSearchOptions struct {
	// Provider selects the search backend. Empty means tavily.
	Provider string
	// APIKey overrides TAVILY_API_KEY. Empty selects Tavily's keyless mode.
	APIKey string
	// BaseURL overrides the provider endpoint. Tests use it; production
	// callers leave it empty.
	BaseURL string
	// Client overrides the HTTP client. Tests use it; production callers
	// leave it nil to get a client with webSearchTimeout.
	Client *http.Client
}

// WebSearchResult is one normalized search hit.
type WebSearchResult struct {
	URL       string     `json:"url"`
	Title     string     `json:"title,omitempty"`
	Content   string     `json:"content,omitempty"`
	Published *time.Time `json:"published,omitempty"`
}

// WebSearchDetails is the machine-readable tool detail payload.
type WebSearchDetails struct {
	Provider string            `json:"provider"`
	Results  []WebSearchResult `json:"results"`
}

// WebSearchTool searches the web through Tavily. It is stateless and safe for
// concurrent use, so one instance can serve every session.
type WebSearchTool struct {
	provider string
	apiKey   string
	endpoint string
	client   *http.Client
}

// NewWebSearchTool builds the tool. An unknown provider is an error so a
// misconfigured config.json fails at startup instead of on the first search.
func NewWebSearchTool(opts WebSearchOptions) (*WebSearchTool, error) {
	provider := strings.ToLower(strings.TrimSpace(opts.Provider))
	if provider == "" {
		provider = WebSearchProviderTavily
	}
	if provider != WebSearchProviderTavily {
		return nil, fmt.Errorf("websearch: unsupported provider %q", opts.Provider)
	}
	apiKey := strings.TrimSpace(opts.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv(webSearchAPIKeyEnv))
	}
	endpoint := opts.BaseURL
	if endpoint == "" {
		endpoint = webSearchEndpoint
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: webSearchTimeout}
	}
	return &WebSearchTool{provider: provider, apiKey: apiKey, endpoint: endpoint, client: client}, nil
}

func (t *WebSearchTool) Name() string { return "websearch" }

func (t *WebSearchTool) Description() string {
	return fmt.Sprintf(
		"Search the web for current information beyond your knowledge cutoff. Returns up to %d results "+
			"with titles, URLs, and excerpts. The current year is %d; use it when searching for recent "+
			"information or current events.",
		webSearchMaxResults, time.Now().Year(),
	)
}

func (t *WebSearchTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{"type": "string", "description": "Web search query"},
		},
		"required": []string{"query"},
	}
}

func (t *WebSearchTool) Execute(ctx context.Context, _ string, args map[string]any) (*types.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("Operation aborted")
	}
	query, ok := argString(args, "query")
	query = strings.TrimSpace(query)
	if !ok || query == "" {
		return nil, fmt.Errorf("websearch: missing required 'query' argument")
	}

	results, err := t.search(ctx, query)
	if err != nil {
		return nil, err
	}
	details := WebSearchDetails{Provider: t.provider, Results: results}
	return types.TextResult(formatWebSearchResults(results), details), nil
}

func (t *WebSearchTool) search(ctx context.Context, query string) ([]WebSearchResult, error) {
	body, err := json.Marshal(tavilySearchRequest{
		Query:                query,
		SearchDepth:          "basic",
		ChunksPerSource:      3,
		MaxResults:           webSearchMaxResults,
		IncludePublishedDate: true,
	})
	if err != nil {
		return nil, fmt.Errorf("websearch: encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("websearch: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "myagent")
	if t.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+t.apiKey)
	} else {
		req.Header.Set("X-Tavily-Access-Mode", "keyless")
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("websearch: request failed: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, fmt.Errorf(
			"websearch: authentication failed (HTTP 401); check the configured apiKey or %s",
			webSearchAPIKeyEnv,
		)
	case http.StatusTooManyRequests:
		return nil, fmt.Errorf(
			"websearch: rate limited (HTTP 429); keyless searches are limited, set an API key in the websearch block or %s",
			webSearchAPIKeyEnv,
		)
	default:
		return nil, fmt.Errorf("websearch: request failed (HTTP %d)", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, webSearchMaxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("websearch: read response: %w", err)
	}
	if len(data) > webSearchMaxResponseSize {
		return nil, fmt.Errorf("websearch: response exceeded %s", FormatSize(webSearchMaxResponseSize))
	}

	var parsed tavilySearchResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("websearch: invalid response: %w", err)
	}

	results := make([]WebSearchResult, 0, len(parsed.Results))
	for _, item := range parsed.Results {
		if strings.TrimSpace(item.URL) == "" {
			continue
		}
		results = append(results, WebSearchResult{
			URL:       strings.TrimSpace(item.URL),
			Title:     sanitizeWebSearchTitle(item.Title),
			Content:   truncateWebSearchContent(item.Content),
			Published: parseWebSearchPublishedDate(item.PublishedDate),
		})
		if len(results) == webSearchMaxResults {
			break
		}
	}
	return results, nil
}

type tavilySearchRequest struct {
	Query                string `json:"query"`
	SearchDepth          string `json:"search_depth"`
	ChunksPerSource      int    `json:"chunks_per_source"`
	MaxResults           int    `json:"max_results"`
	IncludePublishedDate bool   `json:"include_published_date"`
}

type tavilySearchResponse struct {
	Results []struct {
		Title         string `json:"title"`
		URL           string `json:"url"`
		Content       string `json:"content"`
		PublishedDate string `json:"published_date"`
	} `json:"results"`
}

// formatWebSearchResults renders hits as compact markdown so the model gets
// titles, source URLs, and excerpts without a JSON blob. Titles and URLs are
// escaped because search results are untrusted remote content.
func formatWebSearchResults(results []WebSearchResult) string {
	if len(results) == 0 {
		return WebSearchNoResults
	}
	var b strings.Builder
	for i, result := range results {
		if i > 0 {
			b.WriteString("\n\n")
		}
		title := escapeWebSearchLabel(result.Title)
		if title == "" {
			title = escapeWebSearchLabel(result.URL)
		}
		fmt.Fprintf(&b, "## [%s](%s)", title, escapeWebSearchURL(result.URL))
		if result.Published != nil {
			fmt.Fprintf(&b, "\nPublished: %s", result.Published.UTC().Format(time.RFC3339))
		}
		if content := sanitizeWebSearchContent(result.Content); content != "" {
			b.WriteString("\n\n")
			b.WriteString(content)
		}
	}
	return b.String()
}

// parseWebSearchPublishedDate accepts Tavily's RFC1123 date and a few common
// alternatives. Missing or malformed dates are omitted rather than failing the
// whole search; publication dates are optional metadata.
func parseWebSearchPublishedDate(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if parsed, err := http.ParseTime(value); err == nil {
		return &parsed
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return &parsed
		}
	}
	return nil
}

// sanitizeWebSearchContent strips terminal control bytes and normalizes line
// endings while preserving paragraph breaks. Excerpts are remote content and
// may be shown in a terminal, so escape bytes must not survive.
func sanitizeWebSearchContent(content string) string {
	var b strings.Builder
	b.Grow(len(content))
	for _, r := range content {
		switch {
		case r == '\n':
			b.WriteByte('\n')
		case r == '\r':
			// Drop; CRLF becomes LF.
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			// Drop ESC and other control bytes.
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sanitizeWebSearchTitle collapses an excerpt title to one clean line.
func sanitizeWebSearchTitle(title string) string {
	return strings.Join(strings.Fields(sanitizeWebSearchContent(title)), " ")
}

var webSearchLabelEscaper = strings.NewReplacer(
	`\`, `\\`,
	`[`, `\[`,
	`]`, `\]`,
	`<`, `\<`,
	`>`, `\>`,
	"`", "\\`",
)

var webSearchURLEscaper = strings.NewReplacer(
	`\`, `%5C`,
	`(`, `%28`,
	`)`, `%29`,
	`<`, `%3C`,
	`>`, `%3E`,
	" ", `%20`,
)

// escapeWebSearchLabel makes a title safe inside a Markdown link label.
func escapeWebSearchLabel(label string) string {
	label = strings.Join(strings.Fields(sanitizeWebSearchContent(label)), " ")
	return webSearchLabelEscaper.Replace(label)
}

// escapeWebSearchURL keeps a URL inside a Markdown link destination.
func escapeWebSearchURL(raw string) string {
	raw = strings.TrimSpace(raw)
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return webSearchURLEscaper.Replace(b.String())
}

// truncateWebSearchContent caps one excerpt at a rune boundary so a chatty
// provider cannot crowd out the rest of the results.
func truncateWebSearchContent(content string) string {
	content = strings.TrimSpace(sanitizeWebSearchContent(content))
	if utf8.RuneCountInString(content) <= webSearchMaxContentRunes {
		return content
	}
	runes := []rune(content)
	return string(runes[:webSearchMaxContentRunes]) + "…"
}

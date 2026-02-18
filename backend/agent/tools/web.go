package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/go-shiori/go-readability"
)

const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_7_2) AppleWebKit/537.36"
const maxRedirects = 5

func stripTags(text string) string {
	reScript := regexp.MustCompile(`(?is)<script[\s\S]*?</script>`)
	reStyle := regexp.MustCompile(`(?is)<style[\s\S]*?</style>`)
	reTags := regexp.MustCompile(`(?is)<[^>]+>`)
	text = reScript.ReplaceAllString(text, "")
	text = reStyle.ReplaceAllString(text, "")
	text = reTags.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "&nbsp;", " ")
	text = strings.ReplaceAll(text, "&amp;", "&")
	text = strings.ReplaceAll(text, "&lt;", "<")
	text = strings.ReplaceAll(text, "&gt;", ">")
	return strings.TrimSpace(text)
}

func normalize(text string) string {
	reSpace := regexp.MustCompile(`[ \t]+`)
	reBreak := regexp.MustCompile(`\n{3,}`)
	text = reSpace.ReplaceAllString(text, " ")
	text = reBreak.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

func validateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("only http/https allowed, got %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("missing domain")
	}
	return nil
}

type WebSearchTool struct {
	APIKey     string
	MaxResults int
}

func (t *WebSearchTool) Name() string { return "web_search" }
func (t *WebSearchTool) Description() string {
	return "Search the web. Returns titles, URLs, and snippets."
}
func (t *WebSearchTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Search query",
			},
			"count": map[string]any{
				"type":        "integer",
				"description": "Results (1-10)",
				"minimum":     1,
				"maximum":     10,
			},
		},
		"required": []any{"query"},
	}
}

func (t *WebSearchTool) Execute(params map[string]any) (string, error) {
	query, _ := params["query"].(string)
	if query == "" {
		return "Error: query is required", nil
	}
	if t.APIKey == "" {
		return "Error: BRAVE_API_KEY not configured", nil
	}
	count := t.MaxResults
	if v, ok := params["count"].(float64); ok {
		count = int(v)
	} else if v, ok := params["count"].(int); ok {
		count = v
	} else if v, ok := params["count"].(int64); ok {
		count = int(v)
	} else if v, ok := params["count"].(string); ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			count = parsed
		}
	}
	if count <= 0 {
		count = 5
	}
	if count > 10 {
		count = 10
	}

	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "https://api.search.brave.com/res/v1/web/search", nil)
	if err != nil {
		return "Error: request failed", nil
	}
	q := req.URL.Query()
	q.Set("q", query)
	q.Set("count", fmt.Sprintf("%d", count))
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", t.APIKey)
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		// One retry for transient timeouts.
		resp, err = client.Do(req)
		if err != nil {
			return fmt.Sprintf("Error: request failed: %v", err), nil
		}
	}
	defer resp.Body.Close()
	fmt.Printf(".................................")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		detail := strings.TrimSpace(string(body))
		if len(detail) > 400 {
			detail = detail[:400] + "..."
		}
		if detail != "" {
			return fmt.Sprintf("Error: %s: %s", resp.Status, detail), nil
		}
		return fmt.Sprintf("Error: %s", resp.Status), nil
	}

	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "Error: invalid response", nil
	}

	results := []string{fmt.Sprintf("Results for: %s", query)}
	items := extractWebResults(parsed)
	if len(items) == 0 {
		return fmt.Sprintf("No results for: %s", query), nil
	}

	for i, item := range items {
		if i >= count {
			break
		}
		m, _ := item.(map[string]any)
		title, _ := m["title"].(string)
		urlStr, _ := m["url"].(string)
		desc, _ := m["description"].(string)
		results = append(results, fmt.Sprintf("%d. %s\n   %s", i+1, title, urlStr))
		if desc != "" {
			results = append(results, fmt.Sprintf("   %s", desc))
		}
	}

	return strings.Join(results, "\n"), nil
}

func extractWebResults(parsed map[string]any) []any {
	web, _ := parsed["web"].(map[string]any)
	if web != nil {
		if items, ok := web["results"].([]any); ok && len(items) > 0 {
			return items
		}
	}

	// Fallback to "mixed" order if web results exist but are not returned directly.
	mixed, _ := parsed["mixed"].(map[string]any)
	main, _ := mixed["main"].([]any)
	if len(main) == 0 {
		return nil
	}

	webResults := []any{}
	if web != nil {
		webResults, _ = web["results"].([]any)
	}
	if len(webResults) == 0 {
		return nil
	}

	out := make([]any, 0, len(main))
	for _, entry := range main {
		m, _ := entry.(map[string]any)
		if m == nil {
			continue
		}
		if t, _ := m["type"].(string); t != "web" {
			continue
		}
		idx := -1
		switch v := m["index"].(type) {
		case float64:
			idx = int(v)
		case int:
			idx = v
		case int64:
			idx = int(v)
		}
		if idx >= 0 && idx < len(webResults) {
			out = append(out, webResults[idx])
		}
	}
	return out
}

type WebFetchTool struct {
	MaxChars int
}

func (t *WebFetchTool) Name() string { return "web_fetch" }
func (t *WebFetchTool) Description() string {
	return "Fetch URL and extract readable content (HTML -> markdown/text)."
}
func (t *WebFetchTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{
				"type":        "string",
				"description": "URL to fetch",
			},
			"extractMode": map[string]any{
				"type": "string",
				"enum": []any{"markdown", "text"},
			},
			"maxChars": map[string]any{
				"type":    "integer",
				"minimum": 100,
			},
		},
		"required": []any{"url"},
	}
}

func (t *WebFetchTool) Execute(params map[string]any) (string, error) {
	rawURL, _ := params["url"].(string)
	if rawURL == "" {
		return "Error: url is required", nil
	}
	if err := validateURL(rawURL); err != nil {
		return fmt.Sprintf(`{"error":"URL validation failed: %s","url":"%s"}`, err.Error(), rawURL), nil
	}
	mode, _ := params["extractMode"].(string)
	if mode == "" {
		mode = "markdown"
	}
	maxChars := t.MaxChars
	if v, ok := params["maxChars"].(float64); ok {
		maxChars = int(v)
	}
	if maxChars <= 0 {
		maxChars = 50000
	}

	client := &http.Client{Timeout: 30 * time.Second}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		return nil
	}

	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Sprintf(`{"error":"%s","url":"%s"}`, err.Error(), rawURL), nil
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Sprintf(`{"error":"%s","url":"%s"}`, err.Error(), rawURL), nil
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	text := string(body)
	extractor := "raw"

	ctype := strings.ToLower(resp.Header.Get("content-type"))
	if strings.Contains(ctype, "application/json") {
		extractor = "json"
	} else if strings.Contains(ctype, "text/html") || strings.HasPrefix(strings.ToLower(text), "<!doctype") || strings.HasPrefix(strings.ToLower(text), "<html") {
		extractor = "readability"
		if extracted, err := extractReadable(rawURL, body, mode); err == nil && strings.TrimSpace(extracted) != "" {
			text = extracted
		} else {
			text = normalize(stripTags(text))
		}
	}

	truncated := false
	if len(text) > maxChars {
		truncated = true
		text = text[:maxChars]
	}

	payload := map[string]any{
		"url":       rawURL,
		"finalUrl":  resp.Request.URL.String(),
		"status":    resp.StatusCode,
		"extractor": extractor,
		"truncated": truncated,
		"length":    len(text),
		"text":      text,
	}
	out, _ := json.Marshal(payload)
	return string(out), nil
}

func extractReadable(rawURL string, body []byte, mode string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	article, err := readability.FromReader(bytes.NewReader(body), parsed)
	if err != nil {
		return "", err
	}

	if mode == "text" {
		return normalize(article.TextContent), nil
	}

	converter := md.NewConverter("", true, nil)
	md, err := converter.ConvertString(article.Content)
	if err != nil || strings.TrimSpace(md) == "" {
		return normalize(stripTags(article.Content)), nil
	}
	md = normalize(md)
	title := strings.TrimSpace(article.Title)
	if title != "" {
		md = "# " + title + "\n\n" + md
	}
	return md, nil
}

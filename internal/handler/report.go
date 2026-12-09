package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// accessEvent is one page view sent to the Discord webhook.
type accessEvent struct {
	Path      string
	Query     string
	Method    string
	Status    int
	Duration  time.Duration
	IP        string
	UserAgent string
	Referer   string
	At        time.Time
}

// Reporter posts page views to a Discord webhook without blocking requests.
// When the queue is full, events are dropped instead of slowing the server.
type Reporter struct {
	url    string
	events chan accessEvent
	client *http.Client
}

// NewReporter starts a background worker that delivers events. It returns nil
// when webhookURL is empty so callers can skip reporting entirely.
func NewReporter(webhookURL string) *Reporter {
	webhookURL = strings.TrimSpace(webhookURL)
	if webhookURL == "" {
		return nil
	}
	r := &Reporter{
		url:    webhookURL,
		events: make(chan accessEvent, 100),
		client: &http.Client{Timeout: 5 * time.Second},
	}
	go r.run()
	return r
}

// Report enqueues an event, dropping it when the buffer is full.
func (r *Reporter) Report(ev accessEvent) {
	if r == nil {
		return
	}
	select {
	case r.events <- ev:
	default:
	}
}

func (r *Reporter) run() {
	for ev := range r.events {
		if err := r.send(ev); err != nil {
			// Reporting must never break the app; keep serving quietly.
			fmt.Printf("discord report failed: %v\n", err)
		}
	}
}

func (r *Reporter) send(ev accessEvent) error {
	schema := ""
	if ev.Query != "" {
		values, err := url.ParseQuery(ev.Query)
		if err == nil {
			schema = values.Get("schema")
		}
	}
	if schema == "" {
		schema = "-"
	}

	payload := map[string]any{
		"username": "SQL Forge",
		"embeds": []map[string]any{{
			"title":       "Page access",
			"color":       0x0969da,
			"description": fmt.Sprintf("**%s** `%s`", ev.Method, ev.Path),
			"timestamp":   ev.At.UTC().Format(time.RFC3339),
			"fields": []map[string]any{
				{"name": "Page", "value": truncate(ev.Path, 200), "inline": true},
				{"name": "Schema", "value": truncate(schema, 100), "inline": true},
				{"name": "Status", "value": fmt.Sprintf("%d", ev.Status), "inline": true},
				{"name": "Duration", "value": ev.Duration.Round(time.Millisecond).String(), "inline": true},
				{"name": "IP", "value": truncate(ev.IP, 100), "inline": true},
				{"name": "Referer", "value": truncate(orDash(ev.Referer), 200), "inline": true},
				{"name": "User agent", "value": truncate(orDash(ev.UserAgent), 300), "inline": false},
			},
			"footer": map[string]any{"text": "SQL Forge access log"},
		}},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := r.client.Post(r.url, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("webhook returned %s", resp.Status)
	}
	return nil
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// clientIP prefers the proxy header and falls back to the socket address.
func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if first, _, ok := strings.Cut(fwd, ","); ok {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(fwd)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// isPageView reports whether a request is an HTML page worth reporting.
// API and asset calls are skipped so one page load does not flood Discord.
func isPageView(path string) bool {
	return path == "/" || path == "/erd"
}

// statusWriter records the status code written by a handler.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// ReportPageViews wraps a handler and reports HTML page views to Discord.
func (s *Service) ReportPageViews(next http.Handler) http.Handler {
	if s.reporter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)

		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		if !isPageView(r.URL.Path) {
			return
		}
		s.reporter.Report(accessEvent{
			Path:      r.URL.Path,
			Query:     r.URL.RawQuery,
			Method:    r.Method,
			Status:    status,
			Duration:  time.Since(start),
			IP:        clientIP(r),
			UserAgent: r.UserAgent(),
			Referer:   r.Referer(),
			At:        time.Now(),
		})
	})
}

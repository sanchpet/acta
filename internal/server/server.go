// Package server is the HTTP side: entries are posted with a token and read as Atom by anyone who
// can reach the listener.
package server

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sanchpet/acta/internal/store"
)

const maxBody = 1 << 20

// Server serves the API over a store.
type Server struct {
	Store *store.Store
	Token string
	// BaseURL is the address readers reach the feeds at. Empty means the Host of each request.
	BaseURL string
	Log     *slog.Logger
}

// Handler returns the routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /feeds/{feed}/entries", s.post)
	mux.HandleFunc("GET /feeds/{feed}/entries/{id}", s.entry)
	mux.HandleFunc("GET /feeds/{file}", s.atom)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

type postRequest struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
	URL     string `json:"url"`
}

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var req postRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.Content) == "" {
		http.Error(w, "title and content are required", http.StatusBadRequest)
		return
	}
	if req.URL != "" {
		if u, err := url.Parse(req.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			http.Error(w, "url must be an absolute http or https URL", http.StatusBadRequest)
			return
		}
	}
	if req.ID == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			s.fail(w, r, err)
			return
		}
		req.ID = hex.EncodeToString(b)
	}

	feed := r.PathValue("feed")
	e, created, err := s.Store.Put(feed, store.Entry{ID: req.ID, Title: req.Title, Content: req.Content, URL: req.URL})
	if errors.Is(err, store.ErrInvalid) {
		http.Error(w, "feed is [a-z0-9-] up to 63, id is [A-Za-z0-9._-] up to 128", http.StatusBadRequest)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("entry stored", "feed", feed, "id", e.ID, "created", created)

	w.Header().Set("Content-Type", "application/json")
	if created {
		w.WriteHeader(http.StatusCreated)
	}
	if err := json.NewEncoder(w).Encode(e); err != nil {
		s.Log.Warn("write response", "err", err)
	}
}

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Author  string      `xml:"author>name"`
	Link    atomLink    `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomEntry struct {
	Title     string      `xml:"title"`
	ID        string      `xml:"id"`
	Published string      `xml:"published"`
	Updated   string      `xml:"updated"`
	Link      atomLink    `xml:"link"`
	Content   atomContent `xml:"content"`
}

type atomContent struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

func (s *Server) atom(w http.ResponseWriter, r *http.Request) {
	feed, ok := strings.CutSuffix(r.PathValue("file"), ".atom")
	if !ok {
		http.NotFound(w, r)
		return
	}
	entries, err := s.Store.Feed(feed)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}

	base := s.base(r)
	doc := atomFeed{
		Title:  feed,
		ID:     "urn:acta:" + feed,
		Author: "acta",
		Link:   atomLink{Rel: "self", Href: base + "/feeds/" + feed + ".atom"},
	}
	var updated time.Time
	for _, e := range entries {
		if e.Updated.After(updated) {
			updated = e.Updated
		}
		link := e.URL
		if link == "" {
			link = base + "/feeds/" + feed + "/entries/" + e.ID
		}
		doc.Entries = append(doc.Entries, atomEntry{
			Title:     e.Title,
			ID:        "urn:acta:" + feed + ":" + e.ID,
			Published: e.Published.Format(time.RFC3339),
			Updated:   e.Updated.Format(time.RFC3339),
			Link:      atomLink{Href: link},
			Content:   atomContent{Type: "html", Body: e.Content},
		})
	}
	doc.Updated = updated.Format(time.RFC3339)

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	// ServeContent answers If-Modified-Since, which feed readers send on every poll.
	http.ServeContent(w, r, "", updated, bytes.NewReader(buf.Bytes()))
}

var entryPage = template.Must(template.New("entry").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:50rem;margin:2rem auto;padding:0 1rem}table{border-collapse:collapse}td,th{padding:.2rem .8rem .2rem 0;text-align:left}</style>
<h1>{{.Title}}</h1>
<p><time datetime="{{.Published}}">{{.Published}}</time></p>
{{.Content}}
</html>
`))

// entry is the page an Atom entry links to when it was posted without a URL of its own.
func (s *Server) entry(w http.ResponseWriter, r *http.Request) {
	e, err := s.Store.Entry(r.PathValue("feed"), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The content is whatever a token holder posted: show it, run none of it.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src https: data:")
	err = entryPage.Execute(w, map[string]any{
		"Title":     e.Title,
		"Published": e.Published.Format(time.RFC3339),
		"Content":   template.HTML(e.Content),
	})
	if err != nil {
		s.Log.Warn("write response", "err", err)
	}
}

func (s *Server) base(r *http.Request) string {
	if s.BaseURL != "" {
		return strings.TrimRight(s.BaseURL, "/")
	}
	return "http://" + r.Host
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

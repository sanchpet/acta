package server

import (
	"encoding/xml"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sanchpet/acta/internal/store"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := &Server{Store: store.New(t.TempDir(), 10), Token: "secret", Log: slog.New(slog.DiscardHandler)}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func post(t *testing.T, ts *httptest.Server, path, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return do(t, req)
}

func get(t *testing.T, ts *httptest.Server, path string, header ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	return do(t, req)
}

func do(t *testing.T, req *http.Request) (int, string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

func TestPostNeedsToken(t *testing.T) {
	ts := newServer(t)
	for _, token := range []string{"", "wrong"} {
		if code, _ := post(t, ts, "/feeds/capacity/entries", token, `{"title":"t","content":"c"}`); code != http.StatusUnauthorized {
			t.Errorf("token %q: status %d", token, code)
		}
	}
	if code, _ := get(t, ts, "/feeds/capacity.atom"); code != http.StatusNotFound {
		t.Errorf("feed exists after refused posts: %d", code)
	}
}

func TestPostRejectsBadInput(t *testing.T) {
	ts := newServer(t)
	for _, body := range []string{
		`not json`,
		`{"title":"t"}`,
		`{"title":" ","content":"c"}`,
		`{"title":"t","content":"c","extra":1}`,
		`{"title":"t","content":"c","id":"a/b"}`,
		`{"title":"t","content":"c","url":"javascript:alert(1)"}`,
	} {
		if code, _ := post(t, ts, "/feeds/capacity/entries", "secret", body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d", body, code)
		}
	}
	if code, _ := post(t, ts, "/feeds/Bad_Name/entries", "secret", `{"title":"t","content":"c"}`); code != http.StatusBadRequest {
		t.Errorf("bad feed name: status %d", code)
	}
}

func TestPostThenReadAtom(t *testing.T) {
	ts := newServer(t)
	body := `{"id":"2026-w52","title":"Capacity & co","content":"<p>2 to <b>raise</b></p>"}`
	if code, _ := post(t, ts, "/feeds/capacity/entries", "secret", body); code != http.StatusCreated {
		t.Fatalf("first post: %d", code)
	}
	if code, _ := post(t, ts, "/feeds/capacity/entries", "secret", body); code != http.StatusOK {
		t.Fatalf("repeated post: %d", code)
	}
	if code, _ := post(t, ts, "/feeds/capacity/entries", "secret", `{"title":"Linked","content":"c","url":"https://example.com/x"}`); code != http.StatusCreated {
		t.Fatalf("second entry: %d", code)
	}

	code, raw := get(t, ts, "/feeds/capacity.atom")
	if code != http.StatusOK {
		t.Fatalf("atom: %d", code)
	}
	var feed atomFeed
	if err := xml.Unmarshal([]byte(raw), &feed); err != nil {
		t.Fatalf("atom does not parse: %v\n%s", err, raw)
	}
	if feed.Title != "capacity" || feed.Link.Href != ts.URL+"/feeds/capacity.atom" || len(feed.Entries) != 2 {
		t.Fatalf("feed = %+v", feed)
	}
	linked, first := feed.Entries[0], feed.Entries[1]
	if linked.Link.Href != "https://example.com/x" {
		t.Errorf("linked entry href = %q", linked.Link.Href)
	}
	if first.ID != "urn:acta:capacity:2026-w52" || first.Title != "Capacity & co" ||
		first.Content.Type != "html" || first.Content.Body != "<p>2 to <b>raise</b></p>" ||
		first.Link.Href != ts.URL+"/feeds/capacity/entries/2026-w52" {
		t.Errorf("entry = %+v", first)
	}

	code, page := get(t, ts, "/feeds/capacity/entries/2026-w52")
	if code != http.StatusOK || !strings.Contains(page, "<p>2 to <b>raise</b></p>") || !strings.Contains(page, "Capacity &amp; co") {
		t.Errorf("entry page: %d\n%s", code, page)
	}
}

func TestAtomNotModified(t *testing.T) {
	ts := newServer(t)
	if code, _ := post(t, ts, "/feeds/capacity/entries", "secret", `{"title":"t","content":"c"}`); code != http.StatusCreated {
		t.Fatalf("post: %d", code)
	}
	resp, err := http.Get(ts.URL + "/feeds/capacity.atom")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	lm := resp.Header.Get("Last-Modified")
	if lm == "" {
		t.Fatal("no Last-Modified")
	}
	if code, _ := get(t, ts, "/feeds/capacity.atom", "If-Modified-Since", lm); code != http.StatusNotModified {
		t.Errorf("conditional get: %d", code)
	}
}

func TestNotFound(t *testing.T) {
	ts := newServer(t)
	for _, path := range []string{"/feeds/none.atom", "/feeds/none", "/feeds/none/entries/x", "/"} {
		if code, _ := get(t, ts, path); code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, code)
		}
	}
	if code, _ := get(t, ts, "/healthz"); code != http.StatusNoContent {
		t.Errorf("healthz: %d", code)
	}
}

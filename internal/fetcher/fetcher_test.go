package fetcher

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// chartServer is a loopback stand-in for the STRI chart host. It serves body
// with lastModified (when set) and answers 304 when the client's
// If-Modified-Since matches.
type chartServer struct {
	mu           sync.Mutex
	body         []byte
	lastModified string
	status       int
	seenIMS      []string
}

func (s *chartServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ims := r.Header.Get("If-Modified-Since")
	s.seenIMS = append(s.seenIMS, ims)
	if s.status != 0 {
		w.WriteHeader(s.status)
		return
	}
	if s.lastModified != "" && ims == s.lastModified {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if s.lastModified != "" {
		w.Header().Set("Last-Modified", s.lastModified)
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(s.body)
}

func TestFetchCachesByLastModified(t *testing.T) {
	cs := &chartServer{body: []byte("png-v1"), lastModified: "Wed, 22 Apr 2026 12:00:00 GMT"}
	srv := httptest.NewServer(cs)
	defer srv.Close()
	f := New()
	url := srv.URL + "/Bocas_24hrs.png"

	steps := []struct {
		name        string
		before      func()
		wantBody    []byte
		wantChanged bool
		wantIMS     string
	}{
		{"first fetch downloads", nil, []byte("png-v1"), true, ""},
		{"unchanged chart is skipped", nil, nil, false, "Wed, 22 Apr 2026 12:00:00 GMT"},
		{
			name: "updated chart downloads again",
			before: func() {
				cs.mu.Lock()
				cs.body, cs.lastModified = []byte("png-v2"), "Wed, 22 Apr 2026 12:15:00 GMT"
				cs.mu.Unlock()
			},
			wantBody: []byte("png-v2"), wantChanged: true, wantIMS: "Wed, 22 Apr 2026 12:00:00 GMT",
		},
		{"new Last-Modified is remembered", nil, nil, false, "Wed, 22 Apr 2026 12:15:00 GMT"},
	}
	for i, st := range steps {
		if st.before != nil {
			st.before()
		}
		body, changed, err := f.Fetch(url)
		if err != nil {
			t.Fatalf("%s: Fetch error: %v", st.name, err)
		}
		if changed != st.wantChanged || !bytes.Equal(body, st.wantBody) {
			t.Errorf("%s: Fetch = (%q, %v), want (%q, %v)", st.name, body, changed, st.wantBody, st.wantChanged)
		}
		cs.mu.Lock()
		gotIMS := cs.seenIMS[i]
		cs.mu.Unlock()
		if gotIMS != st.wantIMS {
			t.Errorf("%s: sent If-Modified-Since %q, want %q", st.name, gotIMS, st.wantIMS)
		}
	}
}

func TestFetchWithoutLastModifiedAlwaysChanged(t *testing.T) {
	cs := &chartServer{body: []byte("png")}
	srv := httptest.NewServer(cs)
	defer srv.Close()
	f := New()

	for i := 0; i < 2; i++ {
		body, changed, err := f.Fetch(srv.URL + "/chart.png")
		if err != nil || !changed || string(body) != "png" {
			t.Fatalf("fetch %d = (%q, %v, %v), want (\"png\", true, nil)", i, body, changed, err)
		}
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.seenIMS[1] != "" {
		t.Errorf("sent If-Modified-Since %q with nothing cached", cs.seenIMS[1])
	}
}

func TestFetchErrors(t *testing.T) {
	cs := &chartServer{status: http.StatusInternalServerError}
	srv := httptest.NewServer(cs)
	url := srv.URL + "/chart.png"

	f := New()
	if _, changed, err := f.Fetch(url); err == nil || changed || !strings.Contains(err.Error(), "unexpected status 500") {
		t.Errorf("Fetch(500) = (changed %v, err %v), want an unexpected-status error", changed, err)
	}

	srv.Close()
	if _, changed, err := f.Fetch(url); err == nil || changed {
		t.Errorf("Fetch(closed server) = (changed %v, err %v), want an error", changed, err)
	}

	if _, _, err := f.Fetch("http://bad host/"); err == nil {
		t.Error("Fetch(invalid URL) succeeded, want an error")
	}
}

package console

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestWebEmbedServesIndexAndAssets(t *testing.T) {
	hub, err := NewHub(filepath.Join(t.TempDir(), "hub-state.json"), "", "1.1.0-test")
	if err != nil {
		t.Fatalf("NewHub failed: %v", err)
	}
	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)

	// 1. Root index.html should inject app version and have no inline event handlers
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / returned %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "v1.1.0-test") {
		t.Fatalf("GET / did not inject app version into index.html")
	}
	if strings.Contains(body, "<!-- app-version -->") {
		t.Fatalf("GET / left unreplaced <!-- app-version --> placeholder")
	}
	if regexp.MustCompile(`(?i)\son[a-z]+\s*=`).MatchString(body) {
		t.Fatalf("GET / contains inline event handler attribute")
	}

	// 2. Every /assets/* referenced in index.html must be embedded and served with 200
	reAsset := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`)
	matches := reAsset.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		t.Fatalf("GET / index.html references no /assets/* bundles")
	}
	for _, m := range matches {
		assetPath := m[1]
		aReq := httptest.NewRequest(http.MethodGet, assetPath, nil)
		aRec := httptest.NewRecorder()
		mux.ServeHTTP(aRec, aReq)
		if aRec.Code != http.StatusOK || aRec.Body.Len() == 0 {
			t.Fatalf("GET %s returned %d (len=%d)", assetPath, aRec.Code, aRec.Body.Len())
		}
	}

	// 3. favicon.png must be embedded and served with 200
	fReq := httptest.NewRequest(http.MethodGet, "/favicon.png", nil)
	fRec := httptest.NewRecorder()
	mux.ServeHTTP(fRec, fReq)
	if fRec.Code != http.StatusOK || fRec.Body.Len() == 0 {
		t.Fatalf("GET /favicon.png returned %d (len=%d)", fRec.Code, fRec.Body.Len())
	}
}

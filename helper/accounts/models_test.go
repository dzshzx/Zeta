package accounts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
)

func saidKey(err error) string {
	var said *locales.Error
	if errors.As(err, &said) {
		return said.Key
	}
	return ""
}

func TestFetchModelsJSONAndFilter(t *testing.T) {
	const testKey = "sk-test-secret-key"
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("跨源重定向不应发送请求")
	}))
	defer other.Close()

	big := strings.Repeat("x", modelsLimit+16)
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"401", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusUnauthorized) }, "errModelsAuth"},
		{"403", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusForbidden) }, "errModelsAuth"},
		{"404", http.NotFound, "errModelsNotFound"},
		{"500", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }, "errModelsStatus"},
		{"big", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(big)) }, "errModelsTooLarge"},
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/v1/models", http.StatusFound)
		}, "errModelsRedirect"},
	}
	for _, c := range cases {
		srv := httptest.NewServer(c.handler)
		_, err := FetchModelsJSON(context.Background(), srv.URL+"/v1/models", map[string]string{"Authorization": "Bearer " + testKey})
		srv.Close()
		if saidKey(err) != c.want {
			t.Errorf("%s: got %v, want %s", c.name, err, c.want)
		}
		if err != nil && (strings.Contains(err.Error(), testKey) || strings.Contains(locales.Said(err, "en"), testKey)) {
			t.Errorf("%s leaked key in error", c.name)
		}
	}

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	defer okSrv.Close()
	body, err := FetchModelsJSON(context.Background(), okSrv.URL+"/v1/models", map[string]string{"Authorization": "Bearer " + testKey})
	if err != nil || !strings.Contains(string(body), `"m1"`) {
		t.Fatalf("FetchModelsJSON = (%q, %v)", string(body), err)
	}

	filtered := FilterReflectedModels([]RelayModel{
		{ID: "ok-model", DisplayName: "OK"},
		{ID: "leak-" + testKey, DisplayName: "Leak"},
		{ID: "safe-id", DisplayName: "contains " + testKey},
	}, testKey)
	if len(filtered) != 1 || filtered[0].ID != "ok-model" {
		t.Fatalf("FilterReflectedModels = %+v", filtered)
	}

	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer func() { close(release); slow.Close() }()
	short, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := FetchModelsJSON(short, slow.URL, nil); saidKey(err) != "errModelsTimeout" {
		t.Fatalf("timeout err = %v", err)
	}
}

func TestReadKeyFileAndValidators(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key")
	if _, err := ReadKeyFile(keyPath); saidKey(err) != "errModelsNoKey" {
		t.Fatalf("missing file err = %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("  sk-123  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadKeyFile(keyPath); err != nil || got != "sk-123" {
		t.Fatalf("ReadKeyFile = (%q, %v)", got, err)
	}
	if err := ValidBaseURL("https://relay.example.com"); err != nil {
		t.Fatalf("ValidBaseURL valid: %v", err)
	}
	if err := ValidBaseURL("https://u:p@relay.example.com"); err == nil {
		t.Fatal("ValidBaseURL should reject userinfo")
	}
	if err := ValidRelayModel("gpt-5.4"); err != nil {
		t.Fatalf("ValidRelayModel valid: %v", err)
	}
	if err := ValidRelayModel("bad model"); err == nil {
		t.Fatal("ValidRelayModel should reject whitespace")
	}
}

package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	wailsgithub "github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

func TestReleaseCheckerMapsGitHubRelease(t *testing.T) {
	assetName := "tachograph-linux-amd64"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/test/tachograph/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v2.0.1",
				"html_url":     "https://example.invalid/release",
				"body":         "changes",
				"published_at": "2026-12-24T00:00:00Z",
				"assets": []map[string]any{
					{"name": assetName, "browser_download_url": "https://example.invalid/" + assetName},
					{"name": "SHA256SUMS", "browser_download_url": "https://example.invalid/SHA256SUMS"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := wailsgithub.New(wailsgithub.Config{
		Repository: "test/tachograph",
		BaseURL:    server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	checker := &GitHubReleaseChecker{
		Provider: provider,
		Platform: func() (string, string) { return "linux", "amd64" },
	}
	info, err := checker.Check(context.Background(), "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if info == nil {
		t.Fatal("expected release info")
	}
	if info.Version != "2.0.1" || info.Notes != "changes" || info.AssetName != assetName {
		t.Fatalf("unexpected release info: %+v", info)
	}
	if info.ReleaseURL != "https://example.invalid/release" {
		t.Fatalf("release url = %q", info.ReleaseURL)
	}
	if info.PublishedAt.Format("2006-01-02") != "2026-12-24" {
		t.Fatalf("publishedAt = %v", info.PublishedAt)
	}
}

func TestVersionExists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/tags/v2.0.1", "/releases/tags/2.0.0":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := &VersionClient{HTTP: server.Client(), APIURL: server.URL + "/releases/latest", Version: "2.0.0"}
	if !client.VersionExists(context.Background(), "2.0.0") {
		t.Fatal("expected exact tag match")
	}
	if !client.VersionExists(context.Background(), "2.0.1") {
		t.Fatal("expected v-prefixed tag match")
	}
	if client.VersionExists(context.Background(), "2.0.2") {
		t.Fatal("missing tag must not verify")
	}
	if client.VersionExists(context.Background(), "../bad") {
		t.Fatal("invalid version must not verify")
	}
}

func TestVersionExistsSendsGitHubToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer ghp_secret" {
			t.Errorf("Authorization = %q", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewVersionClient("2.0.0", " ghp_secret ")
	client.HTTP = server.Client()
	client.APIURL = server.URL + "/releases/latest"
	if !client.VersionExists(context.Background(), "2.0.0") {
		t.Fatal("expected tag match")
	}
}

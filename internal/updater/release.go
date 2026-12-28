package updater

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	wailsupdater "github.com/wailsapp/wails/v3/pkg/updater"
	wailsgithub "github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	// Repo is the GitHub repository that publishes Tachograph releases.
	Repo = "TheFranconianCoder/tachograph"
	// ReleasesAPI is the latest-release endpoint.
	ReleasesAPI = "https://api.github.com/repos/" + Repo + "/releases/latest"
	// ChecksumAsset is the checksum sidecar published beside release assets.
	ChecksumAsset = "SHA256SUMS"
)

// Platform returns the Wails updater platform/arch keys for release assets.
// macOS ships one universal .app archive, so both architectures map to
// darwin/universal.
func Platform() (string, string) {
	if runtime.GOOS == "darwin" {
		return "darwin", "universal"
	}

	return runtime.GOOS, runtime.GOARCH
}

// NewProvider builds the GitHub Releases provider used by the Wails updater.
func NewProvider(token string) (*wailsgithub.Provider, error) {
	return wailsgithub.New(wailsgithub.Config{
		Repository:    Repo,
		Token:         strings.TrimSpace(token),
		ChecksumAsset: ChecksumAsset,
	})
}

// ReleaseInfo is the latest Tachograph release reported by a release checker.
type ReleaseInfo struct {
	Version     string
	Notes       string
	ReleaseURL  string
	AssetName   string
	PublishedAt time.Time
}

// ReleaseChecker is the outgoing boundary to the GitHub release provider.
type ReleaseChecker interface {
	Check(ctx context.Context, currentVersion string) (*ReleaseInfo, error)
}

// GitHubReleaseChecker adapts the GitHub provider to the release-check boundary.
type GitHubReleaseChecker struct {
	Provider *wailsgithub.Provider
	Platform func() (string, string)
}

// NewReleaseChecker creates a release checker around a GitHub provider.
func NewReleaseChecker(provider *wailsgithub.Provider) *GitHubReleaseChecker {
	return &GitHubReleaseChecker{Provider: provider, Platform: Platform}
}

// Check queries the latest release for the current platform.
func (c *GitHubReleaseChecker) Check(ctx context.Context, currentVersion string) (*ReleaseInfo, error) {
	if c.Provider == nil {
		return nil, nil
	}
	platform, arch := Platform()
	if c.Platform != nil {
		platform, arch = c.Platform()
	}
	release, err := c.Provider.Check(ctx, wailsupdater.CheckRequest{
		CurrentVersion: currentVersion,
		Platform:       platform,
		Arch:           arch,
	})
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, nil
	}
	info := &ReleaseInfo{
		Version:     release.Version,
		Notes:       release.Notes,
		AssetName:   release.Artifact.Filename,
		PublishedAt: release.PublishedAt,
	}
	if release.Metadata != nil {
		if releaseURL, ok := release.Metadata["github.release.htmlURL"].(string); ok {
			info.ReleaseURL = releaseURL
		}
	}

	return info, nil
}

// VersionVerifier checks whether a Tachograph version has a published release tag.
type VersionVerifier interface {
	VersionExists(ctx context.Context, version string) bool
}

// VersionClient checks whether a released version has a GitHub tag.
type VersionClient struct {
	HTTP    *http.Client
	APIURL  string
	Version string
	Token   string
}

// NewVersionClient builds a client for Tachograph's GitHub releases.
func NewVersionClient(version, token string) *VersionClient {
	return &VersionClient{
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		APIURL:  ReleasesAPI,
		Version: version,
		Token:   strings.TrimSpace(token),
	}
}

// VersionExists reports whether the exact version has a GitHub release tag.
// It only returns true after a 200 response, so a local build is never labeled
// as a GitHub release.
func (c *VersionClient) VersionExists(ctx context.Context, version string) bool {
	version = strings.TrimSpace(strings.TrimPrefix(version, "v"))
	if version == "" || strings.ContainsAny(version, "/\\ ") {
		return false
	}
	base := strings.TrimSuffix(strings.TrimSpace(c.APIURL), "/latest")
	if base == "" || base == c.APIURL {
		base = "https://api.github.com/repos/" + Repo + "/releases"
	}
	for _, tag := range []string{"v" + version, version} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/tags/"+url.PathEscape(tag), nil)
		if err != nil {
			return false
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "tachograph/"+version)
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return false
		}
		_, copyErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		closeErr := resp.Body.Close()
		if copyErr != nil || closeErr != nil {
			return false
		}
		if resp.StatusCode == http.StatusOK {
			return true
		}
		if resp.StatusCode != http.StatusNotFound {
			return false
		}
	}

	return false
}

// ResolveGitHubToken resolves a GitHub token from mise, gh or environment
// variables so release lookups avoid the unauthenticated API rate limit.
func ResolveGitHubToken() string {
	for _, command := range [][]string{
		{"mise", "token", "github", "--raw"},
		{"gh", "auth", "token"},
	} {
		if _, err := exec.LookPath(command[0]); err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		output, err := exec.CommandContext(ctx, command[0], command[1:]...).Output()
		cancel()
		if err == nil {
			if token := strings.TrimSpace(string(output)); token != "" {
				return token
			}
		}
	}
	for _, key := range []string{"MISE_GITHUB_TOKEN", "GITHUB_API_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(key)); token != "" {
			return token
		}
	}

	return ""
}

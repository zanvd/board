package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// ErrNotConfigured is returned when no repository is set.
var ErrNotConfigured = errors.New("update check: no repository configured")

const (
	timeout     = 5 * time.Second
	maxBodySize = 1 << 20
)

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Checker looks up the latest GitHub release of Repo ("owner/name").
type Checker struct {
	Client  Doer
	Repo    string
	Current string // the running build's version, such as "v0.1.0" or "dev"
}

type Result struct {
	Latest string // tag with a leading "v"
	URL    string // release page
	// Newer is true only when both versions are valid semver and Latest is higher than the current one.
	Newer bool
}

// describeSuffix matches what `git describe --tags --always --dirty` appends to a tag: "-<n>-g<hash>", "-dirty",
// or both.
var describeSuffix = regexp.MustCompile(`(-\d+-g[0-9a-f]+)?(-dirty)?$`)

// fullVersion matches a complete vMAJOR.MINOR.PATCH core. semver.IsValid alone also accepts "v1234567"
// (a numeric-only commit hash), which is treated like "dev".
var fullVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+`)

func isReleaseVersion(v string) bool { return fullVersion.MatchString(v) && semver.IsValid(v) }

// normalize cleans a version for comparison. The result may still be invalid  semver (for example "dev");
// callers check with semver.IsValid.
func normalize(v string) string {
	v = strings.TrimSpace(v)
	v = describeSuffix.ReplaceAllString(v, "")
	if v != "" && !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

// Check fetches the latest release and compares it with the current version.
func (c Checker) Check(ctx context.Context) (Result, error) {
	if c.Repo == "" {
		return Result{}, ErrNotConfigured
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	url := "https://api.github.com/repos/" + c.Repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Result{}, fmt.Errorf("update check: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "board/"+c.Current)

	resp, err := c.Client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("update check: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("update check: GitHub returned status %d", resp.StatusCode)
	}

	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodySize)).Decode(&body); err != nil {
		return Result{}, fmt.Errorf("update check: decode response: %w", err)
	}
	latest := normalize(body.TagName)
	if latest == "" {
		return Result{}, errors.New("update check: response has no tag_name")
	}

	res := Result{Latest: latest, URL: body.HTMLURL}
	current := normalize(c.Current)
	if isReleaseVersion(latest) && isReleaseVersion(current) {
		res.Newer = semver.Compare(latest, current) > 0
	}
	return res, nil
}

package apiclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/angelmsger/bitbucket-cli/pkg/transport"
)

// NormalizeBaseURL trims trailing slashes from a base URL.
func NormalizeBaseURL(raw string) string {
	return strings.TrimRight(raw, "/")
}

// Detect recognizes known Cloud hosts and probes other deployments for a
// Bitbucket response. Gateways can return the same login page or denial for
// every path, including paths that do not exist.
func Detect(ctx context.Context, tc *transport.Client, baseURL string) (Flavor, error) {
	if IsCloudHost(baseURL) {
		return FlavorCloud, nil
	}
	base := NormalizeBaseURL(baseURL)
	if probeFlavor(ctx, tc, base+"/rest/api/1.0/application-properties", FlavorDataCenter) {
		return FlavorDataCenter, nil
	}
	if probeFlavor(ctx, tc, base+"/2.0/user", FlavorCloud) {
		return FlavorCloud, nil
	}
	return FlavorAuto, cerrors.New(cerrors.CategoryNetwork, "DETECT_FAILED",
		"could not identify a Bitbucket Cloud user or Data Center application-properties response").
		WithNextSteps("Set the flavor explicitly with --flavor cloud|datacenter.",
			"bitbucket-cli doctor")
}

// IsCloudHost reports whether rawURL points at a Bitbucket Cloud host
// (`bitbucket.org`, `api.bitbucket.org`, or `*.bitbucket.org`).
func IsCloudHost(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	host := ""
	if err == nil && parsed.Host != "" {
		host = parsed.Hostname()
	} else {
		s := strings.TrimSpace(rawURL)
		s = strings.TrimPrefix(s, "//")
		if i := strings.IndexAny(s, "/?#"); i >= 0 {
			s = s[:i]
		}
		host = s
	}
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "bitbucket.org" || host == "api.bitbucket.org" ||
		strings.HasSuffix(host, ".bitbucket.org")
}

func probeFlavor(ctx context.Context, client *transport.Client, endpoint string, flavor Flavor) bool {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(ctx, req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
		return false
	}
	var data struct {
		Version string `json:"version"`
		Type    string `json:"type"`
		UUID    string `json:"uuid"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data) != nil {
		return false
	}
	if flavor == FlavorDataCenter {
		return data.Version != ""
	}
	return data.Type == "user" || data.UUID != ""
}

// Ping verifies connectivity and credentials against the configured flavor.
func (c *apiClient) Ping(ctx context.Context) (ServerInfo, error) {
	info := ServerInfo{Flavor: c.flavor, BaseURL: c.baseURL}
	if _, err := c.CurrentUser(ctx); err != nil {
		return info, err
	}
	info.Reachable = true
	return info, nil
}

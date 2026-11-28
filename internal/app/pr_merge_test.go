package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angelmsger/bitbucket-cli/internal/config"
)

func TestMergeWithCachedAutoFlavor(t *testing.T) {
	for _, cached := range []string{"datacenter", "cloud"} {
		t.Run(cached, func(t *testing.T) {
			t.Setenv("BITBUCKET_FLAVOR", "")
			properties, merges := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.RequestURI() {
				case "GET /bb/rest/api/1.0/application-properties":
					properties++
					fmt.Fprint(w, `{"version":"8.19.0"}`)
				case "GET /bb/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/3":
					fmt.Fprint(w, `{"id":3,"version":2}`)
				case "POST /bb/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/3/merge?version=2":
					merges++
					fmt.Fprint(w, `{"id":3,"state":"MERGED"}`)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					http.Error(w, "sign in", http.StatusUnauthorized)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			err := config.WriteFile(dir, config.File{Contexts: []config.NamedContext{{
				Name: "test", BaseURL: server.URL + "/bb", Flavor: "auto", DetectedFlavor: cached,
			}}})
			if err != nil {
				t.Fatal(err)
			}
			out, err := runCommandCaptureWithFlavor(t, false, "", "", "", "--config", dir, "pr", "merge", "PROJ/demo/3", "--yes")
			if err != nil || merges != 1 || !strings.Contains(out, "MERGED") {
				t.Fatalf("merge got %d writes, output %s, error %v", merges, out, err)
			}
			wantProperties := 0
			if cached == "cloud" {
				wantProperties = 1
			}
			if properties != wantProperties {
				t.Fatalf("got %d probes, want %d", properties, wantProperties)
			}
		})
	}
}

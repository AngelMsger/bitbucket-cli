package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/angelmsger/bitbucket-cli/pkg/transport"
)

func TestDetectBehindGateway(t *testing.T) {
	type reply struct {
		status            int
		contentType, body string
	}
	dc := reply{200, "application/json", `{"version":"8.19.0","buildNumber":"8019000"}`}
	cloud := reply{200, "application/json", `{"type":"user","uuid":"{alice}"}`}
	denied := reply{401, "application/json", `{"error":"login required"}`}
	html := reply{403, "text/html", "sign in"}
	for _, tc := range []struct {
		name             string
		properties, user reply
		want             Flavor
	}{
		{"cloud path returns gateway 401", dc, denied, FlavorDataCenter},
		{"cloud path returns SSO HTML", dc, html, FlavorDataCenter},
		{"Cloud behind a proxy", denied, cloud, FlavorCloud},
		{"gateway denies both paths", denied, denied, FlavorAuto},
		{"unrelated success JSON", reply{200, "application/json", `{"ok":true}`}, html, FlavorAuto},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var response reply
				switch r.URL.Path {
				case "/bb/rest/api/1.0/application-properties":
					response = tc.properties
				case "/bb/2.0/user":
					response = tc.user
				default:
					t.Errorf("unexpected probe %s", r.URL)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", response.contentType)
				w.WriteHeader(response.status)
				_, _ = w.Write([]byte(response.body))
			}))
			defer s.Close()
			got, err := Detect(context.Background(), transport.New(transport.Options{}), s.URL+"/bb")
			if got != tc.want || (err != nil) != (tc.want == FlavorAuto) {
				t.Fatalf("Detect = %s, %v", got, err)
			}
			if err != nil && cerrors.AsCLIError(err).Code != "DETECT_FAILED" {
				t.Fatal(err)
			}
		})
	}
}

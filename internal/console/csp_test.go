package console_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/backplane-labs/backplane/internal/console"
)

// The deployment opens content sources, never scripts.
func TestContentSecurityPolicy(t *testing.T) {
	t.Parallel()

	const files = "https://files.example.com"

	cases := map[string]struct {
		settings            func(*console.Settings)
		connect, img, media string
	}{
		"default": {
			func(*console.Settings) {},
			"connect-src 'self'", "img-src 'self' data:", "media-src 'self'",
		},
		"content origins": {
			func(s *console.Settings) { s.ContentOrigins = []string{files, "http://minio:9000"} },
			"connect-src 'self' " + files + " http://minio:9000",
			"img-src 'self' data: " + files + " http://minio:9000",
			"media-src 'self' " + files + " http://minio:9000",
		},
		"https images": {
			func(s *console.Settings) { s.ContentOrigins, s.HTTPSImages = []string{files}, true },
			"connect-src 'self' " + files, "img-src 'self' data: " + files + " https:", "media-src 'self' " + files,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			e := newEnv(t, nil, tc.settings)
			res := e.request(http.MethodGet, "/", nil)

			want := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
				strings.Join([]string{tc.img, tc.media, "font-src 'self' data:", tc.connect}, "; ") +
				"; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
			if got := res.Header.Get("Content-Security-Policy"); got != want {
				t.Fatalf("policy\n got %s\nwant %s", got, want)
			}
		})
	}
}

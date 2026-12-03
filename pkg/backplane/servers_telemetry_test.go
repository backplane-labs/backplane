package backplane_test

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/backplane-labs/backplane/pkg/backplane"
	"github.com/backplane-labs/backplane/pkg/backplane/build"
)

func BenchmarkPublicHTTP(b *testing.B) {
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	b.Cleanup(func() { otel.SetTracerProvider(previous) })

	h := backplane.PublicHTTPForBenchmark("/files/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	r := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/files/example", http.NoBody)
	w := httptest.NewRecorder()
	b.ReportAllocs()

	for b.Loop() {
		h.ServeHTTP(w, r)
	}
}

func TestPublicHTTPExportsOnlyRegisteredRoute(t *testing.T) {
	const marker = "synthetic-request-marker"
	const commit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	previousCommit, previousVersion := build.Commit, build.Version
	build.Commit, build.Version = commit, ""
	t.Cleanup(func() { build.Commit, build.Version = previousCommit, previousVersion })

	var mu sync.Mutex
	var spans []*tracepb.Span

	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		compressed, err := gzip.NewReader(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}
		defer compressed.Close()

		body, err := io.ReadAll(compressed)
		batch := &coltracepb.ExportTraceServiceRequest{}
		if err != nil || proto.Unmarshal(body, batch) != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		mu.Lock()
		for _, rs := range batch.GetResourceSpans() {
			var revision string

			for _, attr := range rs.GetResource().GetAttributes() {
				switch attr.GetKey() {
				case "service.version":
					t.Error("unversioned build exported service.version")
				case "vcs.ref.head.revision":
					revision = attr.GetValue().GetStringValue()
				}
			}

			if revision != commit {
				t.Errorf("OTLP commit = %q, want %q", revision, commit)
			}

			for _, ss := range rs.GetScopeSpans() {
				spans = append(spans, ss.GetSpans()...)
			}
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(collector.Close)

	p := setup(t, "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", collector.URL+"/v1/traces")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "http/protobuf")

	svc, err := backplane.Open(t.Context(), func(backplane.Root[testConfig]) (*testState, error) {
		return &testState{}, nil
	}, baseOptions("svc-http-privacy")...)
	if err != nil {
		t.Fatal(err)
	}

	svc.HTTP("/files/", text("file"))
	svc.HTTP("/nested/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Pattern = r.URL.Path
		w.WriteHeader(http.StatusAccepted)
	}))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := run(ctx, svc)
	eventually(t, "ready", ready(p))

	for _, tc := range []struct {
		path string
		code int
	}{
		{"/files/" + marker + "?sample=" + marker, http.StatusOK},
		{"/unknown/" + marker, http.StatusNotFound},
		{"/nested/" + marker, http.StatusAccepted},
	} {
		if got, _, _ := getHost(p.publicURL()+tc.path, "127.0.0.1"); got != tc.code {
			t.Errorf("HTTP got %d, want %d", got, tc.code)
		}
	}

	cancel()
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()

	want := map[int64]string{http.StatusOK: "/files/", http.StatusNotFound: "", http.StatusAccepted: ""}
	for _, span := range spans {
		if span.GetKind() != tracepb.Span_SPAN_KIND_SERVER {
			continue
		}

		var method, route string
		var code int64

		for _, attr := range span.GetAttributes() {
			switch attr.GetKey() {
			case "url.path", "url.full", "url.query", "http.target", "http.url", "client.address", "network.peer.address":
				t.Errorf("public span exported %s", attr.GetKey())
			case "http.request.method":
				method = attr.GetValue().GetStringValue()
			case "http.route":
				route = attr.GetValue().GetStringValue()
			case "http.response.status_code":
				code = attr.GetValue().GetIntValue()
			}
		}

		if strings.Contains(span.String(), marker) {
			t.Error("public span exported request data")
		}

		if expected, ok := want[code]; !ok || route != expected || method != http.MethodGet {
			t.Errorf("public span: status %d, method %q, route %q; want registered route %q", code, method, route, expected)
		}

		delete(want, code)
	}

	if len(want) != 0 {
		t.Fatalf("missing public HTTP spans for %v", want)
	}
}

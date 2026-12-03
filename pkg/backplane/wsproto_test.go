package backplane_test

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	otelcodes "go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/gopherex/ws-proto/wsrpc"

	hellov1 "github.com/backplane-labs/backplane/examples/hello/proto/hello/v1"
	"github.com/backplane-labs/backplane/pkg/backplane"
	"github.com/backplane-labs/backplane/pkg/backplane/api"
	"github.com/backplane-labs/backplane/pkg/backplane/wsproto"
)

type userKey struct{}

// gateway is a connection-oriented ws-proto endpoint: it admits a
// connection by its token, keeps its identity in the connection's context
// and can break it, and sees every call on it.
type gateway struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	calls  []string
	closed chan struct{}
}

func (g *gateway) connection(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("Authorization")
		if user == "" {
			http.Error(w, "no token", http.StatusUnauthorized)

			return
		}

		ctx, cancel := context.WithCancel(context.WithValue(r.Context(), userKey{}, user))
		defer cancel()

		g.mu.Lock()
		g.cancel = cancel
		g.mu.Unlock()

		next.ServeHTTP(w, r.WithContext(ctx))
		close(g.closed)
	})
}

func (g *gateway) call(next wsrpc.Handler) wsrpc.Handler {
	return func(ctx context.Context, s *wsrpc.Stream) error {
		user, _ := ctx.Value(userKey{}).(string)

		g.mu.Lock()
		g.calls = append(g.calls, user+" "+s.Method())
		g.mu.Unlock()

		if err := s.SendHeader(map[string]string{"contract-layer": "42"}); err != nil {
			return status.Errorf(codes.Internal, "send response header: %v", err)
		}

		return next(ctx, s)
	}
}

func (g *gateway) breakConnection() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.cancel()
}

func (g *gateway) seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return slices.Clone(g.calls)
}

// greet is a ws-proto handler registered on the server directly, as
// generated Register<Service>Handler functions do.
func greet(ctx context.Context, s *wsrpc.Stream) error {
	var in hellov1.GreetRequest
	if err := s.Recv(&in); err != nil {
		return err
	}

	if in.GetName() == "panic" {
		panic("ws boom")
	}

	user, _ := ctx.Value(userKey{}).(string)

	return s.Send(&hellov1.GreetResponse{Greeting: "hi " + in.GetName() + " from " + user})
}

func TestWSProtoConnections(t *testing.T) {
	const traceID, parentID = "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7"

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	prevProvider, prevPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(prevProvider)
		otel.SetTextMapPropagator(prevPropagator)
	})

	p := setup(t, "")

	svc, err := backplane.Open(t.Context(), func(backplane.Root[testConfig]) (*testState, error) {
		return &testState{}, nil
	}, baseOptions("svc-gateway")...)
	if err != nil {
		t.Fatal(err)
	}

	gate := &gateway{closed: make(chan struct{})}
	wsproto.Serve(svc, "/ws/", api.AnyOrigin(),
		func(s *wsrpc.Server) { s.Register(hellov1.HelloService_Greet_FullMethodName, greet) },
		api.Middleware(gate.connection), api.CallMiddleware(gate.call),
		api.UnknownHandler(func(_ context.Context, s *wsrpc.Stream) error {
			return status.Error(codes.Unimplemented, s.Method())
		}))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := run(ctx, svc)

	eventually(t, "ready", ready(p))

	url := "ws://127.0.0.1:" + p.public + "/ws/"
	if _, err := wsrpc.Dial(ctx, url); err == nil {
		t.Fatal("connection without a token admitted")
	}

	cc, err := wsrpc.Dial(ctx, url, wsrpc.WithHeader(http.Header{"Authorization": {"u1"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	call := func(name string) (string, error) {
		s, err := cc.NewStream(ctx, hellov1.HelloService_Greet_FullMethodName, map[string]string{
			"Traceparent": "00-" + traceID + "-" + parentID + "-01",
			"Tracestate":  "test=present",
		})
		if err != nil {
			return "", err
		}

		if err := s.Send(&hellov1.GreetRequest{Name: name}); err != nil {
			return "", err
		}

		_ = s.CloseSend()

		var out hellov1.GreetResponse

		err = s.Recv(&out)

		return out.GetGreeting(), err
	}

	if _, err := call("panic"); status.Code(err) != codes.Internal {
		t.Fatalf("panicking call: %v", err)
	}

	if got, err := call("w"); err != nil || got != "hi w from u1" {
		t.Fatalf("greet: %q %v", got, err)
	}

	method := "u1 " + hellov1.HelloService_Greet_FullMethodName
	if got := gate.seen(); !slices.Equal(got, []string{method, method}) {
		t.Fatalf("calls seen: %v", got)
	}

	const unknown = "/hello.v1.HelloService/NotRegistered"

	s, err := cc.NewStream(ctx, unknown, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.RecvRawContext(t.Context())
	if status.Code(err) != codes.Unimplemented || status.Convert(err).Message() != unknown {
		t.Errorf("unknown method returned %v, want fallback Unimplemented for %s", err, unknown)
	}

	if header := s.Header()["contract-layer"]; header != "42" {
		t.Errorf("unknown method HEADER: %q, want 42", header)
	}

	if got := gate.seen(); !slices.Equal(got, []string{method, method, "u1 " + unknown}) {
		t.Errorf("calls seen: %v", got)
	}

	gate.breakConnection()

	select {
	case <-gate.closed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	if _, err := call("after"); err == nil {
		t.Fatal("call on a broken connection")
	}

	cancel()

	if err := wait(t, done); err != nil {
		t.Fatalf("run: %v", err)
	}

	var serverSpans, failures int

	for _, span := range recorder.Ended() {
		if span.SpanKind() != trace.SpanKindServer || span.SpanContext().TraceID().String() != traceID {
			continue
		}

		serverSpans++

		if span.InstrumentationScope().Name != "github.com/gopherex/ws-proto/wsrpc" {
			t.Errorf("unexpected server instrumentation: %s", span.InstrumentationScope().Name)
		}

		parent := span.Parent()
		if parent.SpanID().String() != parentID || !parent.IsRemote() || parent.TraceState().String() != "test=present" {
			t.Errorf("server span did not continue the OPEN context: %v", parent)
		}

		if span.Status().Code == otelcodes.Error {
			failures++
		}
	}

	if serverSpans != 2 || failures != 1 {
		t.Errorf("want one server span for each RPC and one panic failure; got %d spans, %d failures", serverSpans, failures)
	}
}

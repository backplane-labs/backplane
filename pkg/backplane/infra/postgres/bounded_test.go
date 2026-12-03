package postgres_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/backplane-labs/backplane/pkg/backplane/config"
	"github.com/backplane-labs/backplane/pkg/backplane/infra/postgres"
	"github.com/backplane-labs/backplane/pkg/backplane/internal/testlog"
)

func TestColdPoolUsesConnectDeadline(t *testing.T) {
	t.Parallel()

	dsn := os.Getenv("BACKPLANE_TEST_PG")
	if dsn == "" {
		t.Skip("BACKPLANE_TEST_PG not set")
	}

	for _, tc := range []struct {
		name    string
		connect time.Duration
		caller  time.Duration
		wantErr bool
	}{
		{"slower than acquire timeout", 2 * time.Second, 2 * time.Second, false},
		{"connect deadline", 160 * time.Millisecond, 2 * time.Second, true},
		{"caller deadline", 2 * time.Second, 160 * time.Millisecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			endpoint, err := url.Parse(dsn)
			if err != nil || endpoint.Host == "" {
				t.Fatal("BACKPLANE_TEST_PG must be a PostgreSQL URL")
			}

			endpoint.Host = slowAfterFirst(t, endpoint.Host, 400*time.Millisecond)
			db, err := postgres.Open(t.Context(), testlog.Discard(), postgres.Config{
				DSN: config.Secret(endpoint.String()), ConnectTimeout: tc.connect,
				Pool: postgres.Pool{MaxConns: 1, AcquireTimeout: 80 * time.Millisecond},
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(db.Close)
			db.Pool.Reset()

			ctx, cancel := context.WithTimeout(t.Context(), tc.caller)
			defer cancel()

			var n int
			err = db.DB.QueryRow(ctx, "SELECT 1").Scan(&n)
			if errors.Is(err, postgres.ErrAcquireTimeout) {
				t.Fatalf("a cold dial was reported as pool saturation: %v", err)
			}

			if tc.wantErr {
				if !errors.Is(err, context.DeadlineExceeded) && !pgconn.Timeout(err) {
					t.Fatalf("want a connection/caller timeout, got %v", err)
				}

				return
			}

			if err != nil || n != 1 {
				t.Fatalf("cold query = %d, %v", n, err)
			}
		})
	}
}

func BenchmarkPooledQuery(b *testing.B) {
	dsn := os.Getenv("BACKPLANE_TEST_PG")
	if dsn == "" {
		b.Skip("BACKPLANE_TEST_PG not set")
	}

	db, err := postgres.Open(b.Context(), testlog.Discard(), postgres.Config{DSN: config.Secret(dsn)})
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(db.Close)
	b.ReportAllocs()

	for b.Loop() {
		var n int
		if err := db.DB.QueryRow(b.Context(), "SELECT 1").Scan(&n); err != nil {
			b.Fatal(err)
		}
	}
}

// slowAfterFirst lets Open's initial connection through, then delays handshakes.
func slowAfterFirst(t *testing.T, upstream string, delay time.Duration) string {
	t.Helper()

	var lc net.ListenConfig

	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		_ = ln.Close()
		<-done
	})

	go func() {
		defer close(done)

		var connections sync.WaitGroup
		defer connections.Wait()

		for first := true; ; first = false {
			client, err := ln.Accept()
			if err != nil {
				return
			}

			connections.Go(func() { proxyPostgres(ctx, client, upstream, delay, first) })
		}
	}()

	return ln.Addr().String()
}

func proxyPostgres(ctx context.Context, client net.Conn, upstream string, delay time.Duration, first bool) {
	defer client.Close()

	if !first {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}
	}

	var dialer net.Dialer

	server, err := dialer.DialContext(ctx, "tcp", upstream)
	if err != nil {
		return
	}
	defer server.Close()

	stop := context.AfterFunc(ctx, func() {
		_ = client.Close()
		_ = server.Close()
	})
	defer stop()

	var copies sync.WaitGroup

	copies.Go(func() {
		_, _ = io.Copy(server, client)
		_ = server.Close()
	})
	_, _ = io.Copy(client, server)
	_ = client.Close()
	copies.Wait()
}

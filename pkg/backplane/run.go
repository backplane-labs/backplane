package backplane

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/gopherex/xlog"

	backplanev1 "github.com/backplane-labs/backplane/backplanepb/v1"
	"github.com/backplane-labs/backplane/pkg/backplane/internal/node"
)

const devManifestPrefix = "0.0.0+dev."

// Run brings the service up and blocks until ctx ends, SIGINT/SIGTERM
// arrives or a node's goroutine fails; then stops everything within the
// shutdown budget. A stop requested during start is not an error. A signal
// during the stop exits the process at once with status 1.
func (c *core) Run(ctx context.Context) error {
	c.mu.Lock()
	if c.phase != declaring {
		c.mu.Unlock()

		return ErrClosed
	}

	c.phase = running
	c.mu.Unlock()

	if c.opts.slog {
		prev := slog.Default()

		slog.SetDefault(slog.New(xlog.NewSlogHandler(c.log)))

		defer slog.SetDefault(prev)
	}

	m, err := c.seal()
	if err != nil {
		return errors.Join(fmt.Errorf("backplane: manifest: %w", err), c.conf.Close())
	}

	if c.opts.manifest {
		return errors.Join(printManifest(c.opts.stdout, m), c.conf.Close())
	}

	c.tail(m)

	if c.cfg.InternalSecret.Reveal() == "" {
		c.log.Warn("internal secret not set: the internal API and UI on the platform port are open to anyone who reaches it")
	}

	sigs, stopSignals := c.signals()
	defer stopSignals()

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	stopping, done := make(chan struct{}), make(chan struct{})
	defer close(done)

	go c.watchSignals(sigs, cancelRun, stopping, done)

	started, cause := c.start(runCtx)
	if started {
		select {
		case <-runCtx.Done():
			c.log.Info("stopping")
		case err := <-c.svc.Failed():
			cause = fmt.Errorf("backplane: %w", err)
		}
	}

	close(stopping)

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.cfg.Shutdown.Timeout)
	defer cancel()

	if err := c.svc.Stop(stopCtx); err != nil {
		return errors.Join(cause, fmt.Errorf("backplane: stop: %w", err))
	}

	return cause
}

// start brings the tree up within Start.Timeout. It reports whether it
// completed and why not (nil for a stop requested during it).
func (c *core) start(runCtx context.Context) (bool, error) {
	startCtx, cancel := context.WithTimeoutCause(runCtx, c.cfg.Start.Timeout, errStartTimeout)
	defer cancel()

	err := c.svc.Start(startCtx)

	switch {
	case err == nil:
		return true, nil
	case errors.Is(context.Cause(startCtx), errStartTimeout):
		return false, fmt.Errorf("backplane: start: not ready within %v: %w", c.cfg.Start.Timeout, err)
	case runCtx.Err() == nil:
		return false, fmt.Errorf("backplane: start: %w", err)
	default:
		c.log.Info("stopped during start")

		return false, nil
	}
}

// errStartTimeout is the cause of a start past Start.Timeout: the tree's
// error then names the node that was still starting.
var errStartTimeout = errors.New("start timeout")

// Validate reports the declaration errors Run would fail with — a prefix
// served twice, api.MTLS and plain routes on one port, api.MTLS without a
// mesh, a reserved package, ... — without starting anything. Declarations
// stay open: call it after the last one, e.g. in a test of the function
// that declares the service's routes.
func (c *core) Validate() error {
	if _, err := c.manifest.Build(); err != nil {
		return fmt.Errorf("backplane: build: %w", err)
	}

	return nil
}

// seal assigns unversioned builds a catalog key without changing their
// reported product version.
func (c *core) seal() (*backplanev1.Manifest, error) {
	c.manifest.Seal()

	m, err := c.manifest.Build()
	if err != nil {
		return nil, fmt.Errorf("build: %w", err)
	}

	if m.GetVersion() == "" {
		raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			return nil, fmt.Errorf("hash preview manifest: %w", err)
		}

		sum := sha256.Sum256(append(append(raw, 0), c.build.Commit...))
		m.Version = devManifestPrefix + hex.EncodeToString(sum[:6])
	}

	return m, nil
}

// tail adds the nodes that follow the author's tree:
//
// internal API, public listeners, drain, catalog registration and readiness.
func (c *core) tail(m *backplanev1.Manifest) {
	sd := c.cfg.Shutdown
	listeners := &window{d: sd.Listeners, reserve: sd.Reserve}

	gn := c.svc.Child("internal-api", node.System, false)
	gn.OnStart(func(context.Context) error { c.gate.Open(); return nil })
	gn.OnStop(c.gate.Close)
	gn.Budget(listeners.derive)

	for _, p := range c.public {
		c.listen("public"+p.addr, p.addr, p.grpc, c.publicHandler(p), c.listenOptions(p)...).Budget(listeners.derive)
	}

	dn := c.svc.Child("drain", node.System, false)
	dn.OnStop(func(ctx context.Context) error { return pause(ctx, c.drainFor(ctx)) })

	// The instance state is published from the consul node ahead of the
	// tree; the catalog registration waits for here.
	if c.consulPresence = c.presence(m); c.consulPresence != nil {
		rn := c.svc.Child("register", node.System, false)
		rn.OnStart(c.consulPresence.Register)
		rn.OnStop(c.consulPresence.Deregister)
	}

	sn := c.svc.Child("serving", node.System, false)
	sn.OnStart(func(ctx context.Context) error { c.health.Serving(ctx, true); return nil })
	sn.OnStop(func(ctx context.Context) error { c.health.Serving(ctx, false); return nil })
}

// pause waits d or until ctx ends: load balancers catch up with the
// deregistration before listeners close.
func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}

	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("drain: %w", ctx.Err())
	}
}

// presence builds the explicitly installed discovery driver.
func (c *core) presence(m *backplanev1.Manifest) Presence { //nolint:ireturn // discovery is an installed driver
	if err := c.conf.Degraded(); err != nil {
		c.log.Warn("remote config unavailable, retrying", xlog.Err(err))
	}

	if !c.cfg.Consul.Enabled() || c.opts.presence == nil {
		c.log.Warn("discovery not configured: unregistered, config from env/file only")
		return nil
	}

	presence, err := c.opts.presence(PresenceParams{
		Config: c.cfg, Identity: c.id, Manifest: m, Log: c.log, Configuration: c.conf,
		PlatformPort: port16(c.cfg.InternalPort),
		PrimaryPort:  c.primaryPort(), Listeners: c.listeners(),
		Commit: c.build.Commit, Transports: c.transports, Nodes: c.nodes,
	})
	if err != nil {
		c.log.Warn("discovery presence", xlog.Err(err))
		return nil
	}

	return presence
}

// port16 narrows a schema-validated port (1..65535).
func port16(p int64) uint16 { return uint16(p) } //nolint:gosec // validated by the config schema

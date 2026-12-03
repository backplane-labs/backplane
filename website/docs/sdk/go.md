# Build a Go service

The SDK entrypoint is `github.com/backplane-labs/backplane/pkg/backplane`. A service builds a typed state tree, registers its public and internal interfaces, then runs under a managed lifecycle.

```bash
go mod init example.com/my-service
go get github.com/backplane-labs/backplane@v0.1.1
```

## Minimal service

This complete program uses the core SDK without selecting infrastructure drivers:

```go
package main

import (
    "context"
    "fmt"
    "net/http"
    "os"

    "github.com/backplane-labs/backplane/pkg/backplane"
    "github.com/backplane-labs/backplane/pkg/backplane/config"
)

type Config struct {
    config.Backplane `json:"backplane"`
}

type State struct{}

func NewState(root backplane.Root[Config]) (*State, error) {
    return &State{}, nil
}

func run(ctx context.Context) error {
    svc, err := backplane.Open(ctx, NewState)
    if err != nil {
        return err
    }
    svc.HTTP("/hello/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        _, _ = fmt.Fprintln(w, "Hello")
    }))
    return svc.Run(ctx)
}

func main() {
    if err := run(context.Background()); err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }
}
```

Build identity is normally set by your build pipeline. The repository demonstrates linker flags for `pkg/backplane/build.Service`, `Version`, `Commit` and `Date`. Use a stable service name and a distinct build version when changing its contracts. Every version is immutable, including versions with `+` build metadata. If Consul already holds different declarations for the same service/version, `Run` fails before this process publishes its instance state or registers in the catalog. Replicas with identical declarations may share a version. See the [configuration reference](../reference/configuration.md) for identity overrides and listener defaults.

Without a stamped or Go module version, the SDK omits `version` from service logs and `service.version` from its OTLP resource. A known commit is reported separately as `commit` in logs and `vcs.ref.head.revision` in OTLP. Consul still uses a `0.0.0+dev.<fingerprint>` key for an unversioned manifest, derived from the commit and declarations. The key is shared by the manifest and instance state, not used as a telemetry version. An explicit version, including a CalVer tag, passes through unchanged.

## Add infrastructure intentionally

Install Consul with `consul.Driver()` from `pkg/backplane/drivers/consul`. A service that needs a database, NATS or Temporal adds the corresponding `pkg/backplane/infra` provider to its own dependency tree. The provider supplies a native client.

`Open` can fail during configuration, schema construction or tree creation. Return the error. After successful construction, `Run` owns startup and shutdown. If setup fails before `Run`, close the service before returning, as the hello example does when its UI filesystem cannot be opened.

## Recommended service layout

```text
cmd/service/main.go       configuration, NewState, endpoint registration
internal/store/          dependency providers
internal/domain/         application logic
internal/flows/          Temporal workflows, if required
internal/web/            HTTP handlers and API documents
proto/                   public and internal RPC contracts
ui/                      built module bundle and embedding
```

Pass dependencies through constructors. Keep domain components independent of global clients. The complete [hello example](https://github.com/backplane-labs/backplane/tree/master/examples/hello) includes managed listeners, an independently served listener, live configuration and an embedded module.

## Watch service replicas

`root.WatchReplicas(ctx, service, listener, onChange)` follows the healthy
instances of a service using the installed discovery driver. With the Consul
driver, it uses the service's existing Consul address, TLS and ACL settings;
the token needs read access to the watched service and its catalog nodes.
An empty listener name selects the registered primary port. A named listener
selects its tagged address and omits instances that do not advertise it.

The callback receives a full, ordered snapshot of `[]backplane.Replica`
(instance ID and `host:port`), including the first empty snapshot. Subsequent
callbacks run only when the snapshot changes. A temporary catalog failure
leaves the last successful snapshot in effect. Invalid configuration and an
explicit ACL refusal are returned rather than retried. Run the watch in a component's
`Go` function and pass its context to stop on shutdown. If discovery is not
configured, the watch returns `backplane.ErrNoReplicaDiscovery`; opening the
service is unaffected. The SDK discovers addresses but does not choose a
replica or own the consumer's connections.

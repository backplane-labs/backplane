# Typed and live configuration

Embed `config.Backplane` in your application configuration and give domain fields JSON names. Those names become stable configuration paths.

```go
type GreeterConfig struct {
    Salute string `json:"salute" schemapb:"default=Hello" desc:"Word before the name."`
    Suffix config.Live[string] `json:"suffix" schemapb:"default=!" desc:"Greeting suffix."`
    Excited config.Live[bool] `json:"excited" schemapb:"default=false" desc:"Add an exclamation."`
}

type Config struct {
    config.Backplane `json:"backplane"`
    Greeter GreeterConfig `json:"greeter"`
}
```

The `desc` tag is the field's description: the console shows it under the
field. Every field of the SDK's own sections (`backplane`, and the `nats`,
`postgres`, `temporal`, `valkey` connection sections) has one.

A service ships its own defaults with `config.Defaults` (its fields) and
`config.BlockDefaults` (the SDK block), passed through
`backplane.ConfigOptions`. They sit above the schema's defaults and below the
file, the environment and Consul. `backplane.ServerKeepalive(30*time.Second)`
is the block default of `server.grpc_keepalive_time`, for services with long
streams behind NAT; `BACKPLANE_SERVER_GRPC_KEEPALIVE_TIME` still overrides it.

Normal fields are startup configuration. `config.Live[T]` marks fields that can change without restarting. Read them with `Get()` at the point of use; copying a live value into an ordinary field would freeze it.

```go
suffix := cfg.Greeter.Suffix.Get()
cfg.Greeter.Suffix.Watch(func(value string) {
    // React to an accepted value; keep callbacks short.
})
```

Values that only make sense together belong in one live struct: it changes as
a whole, so one `Get()` reads a consistent pair and a watcher sees each pair
once. The console stores it as one value and writes it in one transaction.

```go
type Limits struct {
    Min int `json:"min" schemapb:"default=1"`
    Max int `json:"max" schemapb:"default=10"`
}

func (l Limits) Validate() error {
    if l.Min > l.Max {
        return fmt.Errorf("min %d above max %d", l.Min, l.Max)
    }
    return nil
}

type Config struct {
    config.Backplane `json:"backplane"`
    Limits config.Live[Limits] `json:"limits"`
}
```

A field the update leaves out takes its default. `Validate` on the value's type
runs like a section's, so a pair it refuses is never applied. Separate
`Live[int]` fields, by contrast, change one at a time and a reader can see one
new bound with the other old.

A live value that has to reach something outside the process (a pool size, a
client, a limiter) is carried there by `Apply`, before anyone sees it:

```go
cfg.Pool.Apply(func(size int) error {
    return pool.Resize(size) // an error rejects the update
})
```

Appliers run after `Validate`, on every update (the value loaded at start is
the component's to apply). An error or a panic rejects the whole revision: no
live field changes, `Watch` callbacks do not fire, appliers that already took
it are called again with their previous value, and the instance reports the
revision rejected with `apply <field>: <error>`, as a failed `Validate` does.
The SDK does not retry; the next revision is applied as usual.
`backplanetest.SetLive` runs the appliers too and returns their error.

`root.ConfigRevision()` is the console revision the applied live values come
from. Every save gets a new one, including a rollback or a save that restores
earlier values, and every replica applying it reports the same number; it is
0 without Consul and before the first save. A change of the file or
environment layer keeps it. `root.WatchConfig` calls back once per applied
update, after the fields' own `Watch` callbacks, and never for a rejected one:

```go
root.WatchConfig(func(revision uint64) {
    // Everything from this revision is applied; e.g. report it as seen.
})
```

Live fields are the service's own settings. The SDK's connections (the
`backplane` block's NATS, Temporal and Consul, and the `infra` PostgreSQL,
Valkey and NATS sections) are startup configuration: a new address or
credential takes a restart. The block's one live field is `log_level`.

## Sources and precedence

The service combines file configuration, environment overrides and the distributed live configuration source. Environment variables override file values. The Consul source is filtered to declared live paths, so an operator cannot use live configuration to rewrite a startup-only listener or credential. See [exact configuration names](../reference/configuration.md).

Schemas use the shared schemapb runtime for defaults, constraints, CEL validation and masking. Keep schema annotations and application validators consistent. Configuration schema construction errors should be fixed before deploying the service.

## Domain validation

Implement `Validate() error` for constraints beyond field annotations. The hello example rejects an empty salute and a suffix longer than eight characters or containing a newline. Validation runs at startup and on candidate live updates; a rejected live candidate must not become the active value.

A server can save a schema-valid revision that an instance rejects with its custom validator. The console therefore exposes per-instance desired/applied/rejected state. Application acceptance is a separate step from database persistence.

## Secrets

Bind a live secret to the fields that say where it goes. Whoever changes one of
them has to enter the secret again, so a stored key cannot be redirected to
another host:

```go
type Gateway struct {
    Address string        `json:"address,omitempty"`
    Key     config.Secret `bound:"address" json:"key,omitempty"`
}
```

`bound` takes names from the `json` tags of the same struct, comma-separated.
The platform server checks it on every way of saving and answers
`SECRET_REQUIRED`; `Validate` cannot do this, it runs on the instance after the
revision is saved and does not see the previous value. A binding of a field that
is not secret, or to a field that does not exist, fails the start.

Use secret annotations and deployment secret injection. Do not copy a masked value back as if it were the secret. Keep startup-only secrets outside the operator's live-edit surface. Custom validation errors and watch logs must not disclose values merely because the schema masks them elsewhere.

A `secret` mark masks a value in the console, and the direct runtime records
runs already masked. Temporal history, NATS and service logs keep payloads as
they were, unless history encryption is on (below).

## Temporal payload encryption

Applications that select `infra/temporal` may configure `Encryption` on that provider. Its codec encrypts Temporal payloads, not platform metadata. Clients and workers that exchange encrypted payloads need compatible keys. `RequireEncryption` rejects unsealed payloads; enable it only once old plaintext histories no longer need to be read. A codec does not authorize access to a namespace or bind ciphertext to a particular run.

## Sealing what a service stores

A service that stores a secret it must read back, such as a receiver's
signing secret, seals it with `pkg/backplane/seal`. The section works like a
connection section and the sealer is a dependency:

```go
type Config struct {
    config.Backplane `json:"backplane"`
    Seal seal.Config `json:"seal"` // <SERVICE>_SEAL_KEY, <SERVICE>_SEAL_PREVIOUS
}

sealer := deps.NewDependency(root, seal.New(cfg.Seal), deps.Name("seal"))
sealed, err := sealer.Get().Seal(ctx, secret, []byte(rowID))
secret, err := sealer.Get().Open(ctx, sealed, []byte(rowID))
```

- **Algorithm.** Values are sealed with AES-256-GCM.
- **Associated data.** The last argument is associated data, such as the
  row's id. It isn't stored, `Open` needs the same value, and a sealed value
  copied to another row won't open there.
- **Key.** `key` is base64 of 32 random bytes (`seal.GenerateKey()`).
- **Rotation.**
  1. Set the new key as `key` and the old one in `previous` (comma-separated
     keys that only open).
  2. `Rewrap` the stored values.
  3. Drop `previous`.

### Vault Transit

The `vault` subsection seals through HashiCorp Vault's (or OpenBao's)
Transit engine instead of `key`:

```yaml
seal:
  vault: {addr: https://vault:8200, token: ${VAULT_TOKEN}, key: komeet, mount: transit}
```

- **Envelope encryption.** Every value gets a fresh data key from
  `transit/datakey`. The value is sealed locally with AES-256-GCM and its
  associated data, and keeps the wrapped data key. `Open` has Transit unwrap
  the key. The Transit key itself never leaves Vault.
- **Token.** The token needs `datakey`, `decrypt` and `rewrap` on the key.
- **A key of its own.** Grant no one `encrypt` on the sealer's Transit key.
  Whoever can encrypt with the key can wrap a data key of their choosing
  and forge a value `Open` accepts.
- **Connection.** Use https. The sealer follows no redirect, so the token
  never goes anywhere other than `addr`.
- **Probe.** The dependency probes `sys/health`.
- **Moving from `key` to Vault.** Keep `key` set while values are moved:
  it still opens what it sealed, and `Rewrap` re-seals those values through
  Vault.
- **Rotating the Transit key.** After a rotation in Vault, `Rewrap` moves
  values to the latest key version and leaves current ones as they are.

For the operator workflow, optimistic revisions and rollback, see [change configuration](../guides/configuration.md).

## PostgreSQL migrations

`postgres.Migrations(fsys...)` applies sqld migrations as before. To use a
custom runner, pass `postgres.MigrateWith` instead. The SDK calls it after
pinging Postgres and creating the configured schema, before the dependency is
ready. It passes the startup context and the configured pgx pool. The runner
owns locking, retries and the migration journal; it must not close the pool.
An error prevents the dependency from becoming ready. Configuring both options
is rejected before connecting.

For a Ratel directory (including `ratel.sum`), use `migrate.Apply` from
`github.com/gopherex/ratel/pkg/migrate`:

```go
postgres.MigrateWith(func(ctx context.Context, pool *pgxpool.Pool) error {
    return migrate.Apply(ctx, pool, migrations)
})
```

`Apply` runs expand and backfill. Run Ratel's contract phase separately from
startup. Switching runners does not migrate an existing migration journal.

The PostgreSQL adapter uses pgx v5.13. A batch refused before it acquires a
connection has no transaction (`BatchResults.Tx()` returns `nil`). When
`Batch.BeginTx` starts a transaction, close the batch before using that
transaction. The connection stays checked out until `Commit` or `Rollback`.

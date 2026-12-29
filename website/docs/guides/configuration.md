# Change and roll back configuration

The platform stores revisioned service configuration. A reconciler distributes the desired live fields; each instance reports whether it applied or rejected the revision.

```mermaid
sequenceDiagram
  participant Operator
  participant API
  participant DB as PostgreSQL
  participant Reconciler
  participant Service
  Operator->>API: Save draft with base revision
  API->>DB: Commit revision and audit
  DB-->>API: Saved revision
  API-->>Operator: Persisted
  Reconciler->>DB: Read desired state
  Reconciler->>Service: Distribute live configuration
  Service-->>Reconciler: Applied or rejected
  Operator->>API: Read per-instance status
```

## Edit

1. Open the service's Configuration view.
2. Read the current revision and schema. Edit live fields; startup-only fields require deployment changes.
3. Correct schema/default/CEL validation errors before saving.
4. Save against the revision you read.
5. Inspect every active instance's application status. If rejected, read its reason and correct the candidate.

For hello, `greeter.suffix` and `greeter.excited` are live. `greeter.salute` is a startup field. A suffix longer than eight characters is rejected by hello's custom validator even if a broader schema allowed the value.

## Concurrent edits

The save, the check and the rollback carry a base revision (`base_revision`: the current one the page read, 0 before the first). If another operator saved first, nothing is saved and the answer has a violation with the code `STALE_REVISION`: read the latest configuration and compare changes. A client that leaves the field out is not checked. Rebase the draft intentionally. Do not silently overwrite the newer revision or assume an HTTP/RPC retry is harmless.

## Rollback

Open the desired historical revision, review the diff and request rollback. Rollback records new operator intent; it does not erase history. Check per-instance status again because the old value can be incompatible with a newer service version.

## Secrets and audit

Secrets never leave the server: `GetConfig`, `WatchConfig`, `ListRevisions` and the answers to a save show `"***"` in their place, in the history too. Sent back in an override, `"***"` keeps the value in force, so a page may change one field and send the rest as it read it. With no value to keep the save is refused with `SECRET_REQUIRED`. In a list, `"***"` is kept only for an item that is otherwise unchanged and the only one of its kind.

A service may bind a secret to other fields, such as a gateway key to the gateway's address. When one of them changes, enter the secret again, or clear it with an empty string; otherwise `SaveRevision`, `ValidateOverride` and `Rollback` refuse with `SECRET_REQUIRED`.

Control audit records changed key names and revision identifiers, not configuration values or revision comments. Application logs and validators remain responsible for avoiding secret disclosure.

See [ConfigService](../reference/services/config-service.md) for request fields, errors and snapshot watches, and [SDK configuration](../sdk/configuration.md) for author behavior.

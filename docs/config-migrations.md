# Config migrations

`~/.myagent/config.json` has a schema version. That lets myagent add new
configuration fields after an upgrade without asking the user to hand-edit JSON.

## The version field

```json
{
  "config_version": 1,
  "providers": { "openai": { "type": "openai-compatible", "baseUrl": "https://api.openai.com/v1" } },
  "default_model": "openai/gpt-5.5"
}
```

- `config_version` is an integer. The current version written by this build is
  `config.CurrentConfigVersion` (`1`).
- A config with no `config_version` is treated as version `0`. This is how
  files written by older builds are recognized.
- An invalid `config_version` (for example a string or negative number) makes
  `Load` fail; the file is not silently rewritten.

## When migrations run

`config.Load()`:

1. Reads the raw bytes.
2. Parses them into `map[string]json.RawMessage`.
3. Reads `config_version` and applies every pending migration in order.
4. Stamps the final version and unmarshals into `Config`.
5. Saves the migrated config once, so later loads do no work.

`config.Update()` uses an internal `load(false)` instead: migrations are applied
in memory but not persisted until the callback succeeds. If the callback
returns an error, the file is left untouched. A successful `Update` saves the
migrated config together with its mutation.

`config.Save()` stamps `config_version` on configs constructed in code, so a
freshly built `Config` is never mistaken for a legacy file.

## Why migrations use raw JSON

Migrations operate on `json.RawMessage` values rather than the typed `Config`
struct. The typed struct cannot distinguish three important cases:

```json
{ "websearch": {} }
{ "websearch": false }
{ }
```

All three can produce `WebSearch == nil` after unmarshalling. A raw map lets a
migration ask "is the key present, and what is its literal value?" before
deciding to add a default. This is especially important for opt-in features: an
explicit `false` must not be flipped to enabled by a migration.

## Current migrations

### v0 → v1: web search block

Configs from before web search existed gain:

```json
"websearch": {}
```

That enables the tool in Tavily's keyless mode. The migration only adds the key
when it is **absent**. If the user wrote:

```json
"websearch": false
```

or `null`, the tool stays disabled and the explicit disable is written back to
disk. New configs created by the setup wizard are written directly at version
`1` with `websearch: {}`, so they never need this migration.

## Adding a new migration

1. Increment `CurrentConfigVersion` in `internal/config/migrate.go`.
2. Append a `configMigration` with the new target version:

```go
var configMigrations = []configMigration{
    {target: 1, apply: migrateToV1},
    {target: 2, apply: migrateToV2},
}

func migrateToV2(raw map[string]json.RawMessage) error {
    if _, ok := raw["someNewKey"]; !ok {
        raw["someNewKey"] = json.RawMessage(`{"enabled":true}`)
    }
    return nil
}
```

3. Add tests in `internal/config/config_test.go` covering:
   - an old config with the key absent gets the default;
   - an explicit value is preserved;
   - a config already at the current version is not rewritten.

Guidelines:

- Check key presence with `_, ok := raw[key]` instead of decoding and checking
  for zero values.
- Return an error from `apply` for values the migration cannot understand;
  `Load` wraps it with the target version and leaves the file alone.
- Keep migrations additive and idempotent. They run once per version bump, but
  tests should still tolerate a config that already has the key.

## Related code

| Path | Role |
| --- | --- |
| `internal/config/migrate.go` | Version constant, migration list, raw-JSON runner |
| `internal/config/config.go` | `ConfigVersion` field, custom marshal/unmarshal, `Load`/`Update`/`Save` |
| `internal/config/config_test.go` | Migration and round-trip tests |
| `internal/setup/wizard.go` | Writes fresh configs at the current version |
| `README.md` | User-facing "Config migrations" section |
| `websearch.md` | Web-search implementation notes for the v0 → v1 migration |

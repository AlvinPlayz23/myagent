package config

import (
	"encoding/json"
	"fmt"
)

// CurrentConfigVersion is the schema version written by this build. Configs
// with an older (or missing) version are migrated when Load reads them.
const CurrentConfigVersion = 1

// configMigration upgrades raw config JSON from the previous schema version to
// target. It works on the raw map so a migration can distinguish an absent key
// from an explicit false/null value.
type configMigration struct {
	target int
	apply  func(map[string]json.RawMessage) error
}

var configMigrations = []configMigration{
	{target: 1, apply: migrateToV1},
}

// migrateToV1 adds the opt-in websearch block to configs written before web
// search existed. An explicit "websearch": false or null is left untouched.
func migrateToV1(raw map[string]json.RawMessage) error {
	if _, ok := raw["websearch"]; !ok {
		raw["websearch"] = json.RawMessage(`{}`)
	}
	return nil
}

// migrateConfig applies all pending schema migrations to data. It returns the
// JSON to unmarshal and reports whether the config changed and should be saved.
func migrateConfig(data []byte) ([]byte, bool, error) {
	if len(data) == 0 {
		return data, false, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, false, err
	}
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}

	version := 0
	if value, ok := raw["config_version"]; ok {
		if err := json.Unmarshal(value, &version); err != nil {
			return nil, false, fmt.Errorf("config_version: %w", err)
		}
	}

	changed := false
	for _, migration := range configMigrations {
		if version >= migration.target {
			continue
		}
		if err := migration.apply(raw); err != nil {
			return nil, false, fmt.Errorf("migrate config to v%d: %w", migration.target, err)
		}
		version = migration.target
		changed = true
	}
	if !changed {
		return data, false, nil
	}

	encodedVersion, err := json.Marshal(version)
	if err != nil {
		return nil, false, err
	}
	raw["config_version"] = encodedVersion
	out, err := json.Marshal(raw)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

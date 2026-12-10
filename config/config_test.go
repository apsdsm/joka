package config

import (
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Run("it parses a valid YAML config", func(t *testing.T) {
		dir := t.TempDir()
		orig, _ := os.Getwd()
		os.Chdir(dir)
		defer os.Chdir(orig)

		yaml := `migrations: db/migrations
entities: db/entities
`
		os.WriteFile(".jokarc.yaml", []byte(yaml), 0644)

		cfg, err := Load("")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Migrations != "db/migrations" {
			t.Errorf("expected migrations 'db/migrations', got %q", cfg.Migrations)
		}
		if len(cfg.Entities) != 1 || cfg.Entities[0] != "db/entities" {
			t.Errorf("expected entities 'db/entities', got %q", cfg.Entities)
		}
	})

	t.Run("it returns zero-value config when file is missing", func(t *testing.T) {
		dir := t.TempDir()
		orig, _ := os.Getwd()
		os.Chdir(dir)
		defer os.Chdir(orig)

		cfg, err := Load("")
		if err != nil {
			t.Fatalf("expected no error for missing file, got: %v", err)
		}
		if cfg.Migrations != "" || len(cfg.Entities) != 0 {
			t.Errorf("expected zero-value config, got %+v", cfg)
		}
	})

	t.Run("it returns an error for invalid YAML", func(t *testing.T) {
		dir := t.TempDir()
		orig, _ := os.Getwd()
		os.Chdir(dir)
		defer os.Chdir(orig)

		os.WriteFile(".jokarc.yaml", []byte("{{invalid yaml"), 0644)

		_, err := Load("")
		if err == nil {
			t.Fatal("expected error for invalid YAML, got nil")
		}
	})
}

func TestLoadProfile(t *testing.T) {
	const cfgYAML = `migrations: db/migrations
entities: db/entities
connection:
  source: env
profiles:
  local:
    connection:
      source: env
  dev-remote:
    entities: db/entities-dev
    connection:
      source: aws_secrets_manager
      driver: postgres
      host: 127.0.0.1
      port: 5432
      user: root
      database: lgc
      secret:
        secret_id: lgc
        region: ap-northeast-1
        password_key: pg_root_password
`

	writeCfg := func(t *testing.T) {
		t.Helper()
		dir := t.TempDir()
		orig, _ := os.Getwd()
		os.Chdir(dir)
		t.Cleanup(func() { os.Chdir(orig) })
		if err := os.WriteFile(".jokarc.yaml", []byte(cfgYAML), 0644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("no profile returns the base config", func(t *testing.T) {
		writeCfg(t)
		cfg, err := Load("")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(cfg.Entities) != 1 || cfg.Entities[0] != "db/entities" {
			t.Errorf("expected base entities, got %q", cfg.Entities)
		}
		if cfg.Connection == nil || cfg.Connection.Source != "env" {
			t.Errorf("expected base env connection, got %+v", cfg.Connection)
		}
		if cfg.Profiles == nil {
			t.Error("expected base config to retain profiles map")
		}
	})

	t.Run("profile overlays connection and inherits base fields", func(t *testing.T) {
		writeCfg(t)
		cfg, err := Load("dev-remote")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// inherited from base
		if cfg.Migrations != "db/migrations" {
			t.Errorf("expected inherited migrations, got %q", cfg.Migrations)
		}
		// overridden by profile
		if len(cfg.Entities) != 1 || cfg.Entities[0] != "db/entities-dev" {
			t.Errorf("expected overridden entities, got %q", cfg.Entities)
		}
		if cfg.Connection == nil || cfg.Connection.Source != "aws_secrets_manager" {
			t.Fatalf("expected aws connection, got %+v", cfg.Connection)
		}
		if cfg.Connection.Secret == nil || cfg.Connection.Secret.PasswordKey != "pg_root_password" {
			t.Errorf("unexpected secret config: %+v", cfg.Connection.Secret)
		}
		if cfg.Profiles != nil {
			t.Error("resolved profile config should not carry nested profiles")
		}
	})

	t.Run("unknown profile errors", func(t *testing.T) {
		writeCfg(t)
		if _, err := Load("nope"); err == nil {
			t.Fatal("expected error for unknown profile")
		}
	})
}

func TestLoadSecrets(t *testing.T) {
	const cfgYAML = `secrets:
  seed:
    secret_id: lgc/seed/base
    region: ap-northeast-1
  shared:
    secret_id: lgc/shared
    region: ap-northeast-1
profiles:
  dev-remote:
    secrets:
      seed:
        secret_id: lgc/seed/dev1
        region: ap-northeast-1
  plain:
    entities: db/entities-plain
`

	writeCfg := func(t *testing.T) {
		t.Helper()
		dir := t.TempDir()
		orig, _ := os.Getwd()
		os.Chdir(dir)
		t.Cleanup(func() { os.Chdir(orig) })
		if err := os.WriteFile(".jokarc.yaml", []byte(cfgYAML), 0644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("base secrets are parsed", func(t *testing.T) {
		writeCfg(t)
		cfg, err := Load("")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Secrets["seed"].SecretID != "lgc/seed/base" {
			t.Errorf("unexpected base seed source: %+v", cfg.Secrets["seed"])
		}
	})

	t.Run("profile overlays secrets per source name, keeping base sources", func(t *testing.T) {
		writeCfg(t)
		cfg, err := Load("dev-remote")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Secrets["seed"].SecretID != "lgc/seed/dev1" {
			t.Errorf("expected profile to override seed source, got %+v", cfg.Secrets["seed"])
		}
		if cfg.Secrets["shared"].SecretID != "lgc/shared" {
			t.Errorf("expected base shared source retained, got %+v", cfg.Secrets["shared"])
		}
	})

	t.Run("profile without secrets inherits the base map", func(t *testing.T) {
		writeCfg(t)
		cfg, err := Load("plain")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Secrets["seed"].SecretID != "lgc/seed/base" || cfg.Secrets["shared"].SecretID != "lgc/shared" {
			t.Errorf("expected inherited base secrets, got %+v", cfg.Secrets)
		}
	})
}

func TestLoadState(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(orig)

	yaml := `state:
  backend: s3
  bucket: team-joka
  region: ap-northeast-1
profiles:
  prod:
    state:
      backend: s3
      bucket: team-joka
      key: prod/state.json
      profile: prod-admin
`
	os.WriteFile(".jokarc.yaml", []byte(yaml), 0644)

	base, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if base.State == nil || base.State.Bucket != "team-joka" || base.State.Region != "ap-northeast-1" || base.State.Key != "" {
		t.Errorf("base state = %+v", base.State)
	}

	prod, err := Load("prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prod.State == nil || prod.State.Key != "prod/state.json" || prod.State.Profile != "prod-admin" {
		t.Errorf("profile state = %+v, want the profile's block to replace the base's", prod.State)
	}
}

func TestLoadFrom(t *testing.T) {
	t.Run("it should read the .jokarc.yaml in the named directory, not the working one", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(dir+"/.jokarc.yaml", []byte("root: onc-test\n"), 0644)

		cfg, err := LoadFrom(dir, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Root != "onc-test" {
			t.Errorf("expected root 'onc-test', got %q", cfg.Root)
		}
	})

	t.Run("it should return a zero-value config when the directory has no .jokarc.yaml", func(t *testing.T) {
		cfg, err := LoadFrom(t.TempDir(), "")
		if err != nil {
			t.Fatalf("expected no error for a missing file, got: %v", err)
		}
		if cfg.Root != "" {
			t.Errorf("expected zero-value config, got %+v", cfg)
		}
	})
}

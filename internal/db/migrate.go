package db

import (
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"verity-qa/db/migrations"
)

// NewMigrator constructs a golang-migrate instance backed by embedded SQL files
// and the pgx/v5 PostgreSQL driver.
func NewMigrator(cfg Config) (*migrate.Migrate, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	sourceDriver, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return nil, fmt.Errorf("loading embedded migrations: %w", err)
	}

	// golang-migrate's pgx/v5 driver registers under the "pgx5://" scheme.
	dsn := "pgx5://" + cfg.ConnString()[len("postgres://"):]
	m, err := migrate.NewWithSourceInstance("iofs", sourceDriver, dsn)
	if err != nil {
		return nil, fmt.Errorf("initializing migrator: %w", err)
	}
	return m, nil
}

// RunMigrationsUp applies all pending up migrations and ignores ErrNoChange.
func RunMigrationsUp(cfg Config) error {
	m, err := NewMigrator(cfg)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = m.Close()
	}()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("applying up migrations: %w", err)
	}
	return nil
}

// RunMigrationsDown rolls back the most recent migration (1 step).
func RunMigrationsDown(cfg Config, steps int) error {
	m, err := NewMigrator(cfg)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = m.Close()
	}()

	if steps == 0 {
		if err := m.Down(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
			return fmt.Errorf("rolling back all migrations: %w", err)
		}
		return nil
	}

	if err := m.Steps(steps); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("stepping migrations (%d): %w", steps, err)
	}
	return nil
}

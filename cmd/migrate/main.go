package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"

	"github.com/golang-migrate/migrate/v4"

	"verity-qa/internal/db"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatalf("usage: go run ./cmd/migrate <up|down|steps <n>|version>")
	}

	if err := db.LoadDotEnv(".env"); err != nil {
		log.Fatalf("failed to load .env: %v", err)
	}

	cfg, err := db.LoadConfigFromEnv()
	if err != nil {
		log.Fatalf("invalid database configuration: %v", err)
	}

	cmd := os.Args[1]
	switch cmd {
	case "up":
		if err := db.RunMigrationsUp(cfg); err != nil {
			log.Fatalf("migrate up failed: %v", err)
		}
		printVersion(cfg)
	case "down":
		// Roll back 1 migration by default; pass "all" to drop all migrations.
		steps := -1
		if len(os.Args) >= 3 && os.Args[2] == "all" {
			steps = 0
		}
		if err := db.RunMigrationsDown(cfg, steps); err != nil {
			log.Fatalf("migrate down failed: %v", err)
		}
		printVersion(cfg)
	case "steps":
		if len(os.Args) < 3 {
			log.Fatalf("usage: go run ./cmd/migrate steps <n>")
		}
		n, err := strconv.Atoi(os.Args[2])
		if err != nil {
			log.Fatalf("invalid step count %q: %v", os.Args[2], err)
		}
		if err := db.RunMigrationsDown(cfg, n); err != nil {
			log.Fatalf("migrate steps failed: %v", err)
		}
		printVersion(cfg)
	case "version":
		printVersion(cfg)
	default:
		log.Fatalf("unknown command %q (expected up, down, steps, or version)", cmd)
	}
}

func printVersion(cfg db.Config) {
	m, err := db.NewMigrator(cfg)
	if err != nil {
		log.Fatalf("checking version failed: %v", err)
	}
	defer func() {
		_, _ = m.Close()
	}()

	v, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		fmt.Println("migration version: none (no migrations applied)")
		return
	}
	if err != nil {
		log.Fatalf("reading version failed: %v", err)
	}
	fmt.Printf("migration version: %d (dirty=%v)\n", v, dirty)
}

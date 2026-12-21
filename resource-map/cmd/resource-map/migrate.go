package main

import (
	"context"
	"errors"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// Handles the migrate | check-schema entrypoints of the main resource-map image
func runSchemaCommand(ctx context.Context, config *pgx.ConnConfig, command string) error {
	if command == "check-schema" {
		// Goose normally creates its version table on first use. Only the migration Job may do that.
		config.RuntimeParams["default_transaction_read_only"] = "on"
	}
	db := stdlib.OpenDB(*config)
	defer db.Close()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("db/migrations"),
		goose.WithTableName("public.goose_db_version"), goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}

	// `check-schema` case
	// Gets goose to check if there are pending migrations
	if command == "check-schema" {
		pending, err := provider.HasPending(ctx)
		if err != nil {
			return err
		}
		if pending {
			return errors.New("resource map database has pending migrations")
		}
		return nil
	}

	// `migrate` case, just does a `goose up`
	_, err = provider.Up(ctx)
	return err
}

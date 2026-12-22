package postgres

import (
	"context"
	"database/sql"
	"embed"
	"io/fs"

	// pgx stdlib driver registers the "pgx" database/sql driver used by goose.
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var embedMigrations embed.FS

const migrationLockID = 12003

func runMigrations(ctx context.Context, dsn string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	sub, err := fs.Sub(embedMigrations, "migrations")
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockID(migrationLockID))
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(
		goose.DialectPostgres,
		db,
		sub,
		goose.WithSessionLocker(locker),
		goose.WithTableName("public.notifier_goose_db_version"),
	)
	if err != nil {
		return err
	}
	if _, err = provider.GetDBVersion(ctx); err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

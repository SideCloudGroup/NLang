package database

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"gorm.io/gorm"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate serializes concurrent starts and records each change in the same
// PostgreSQL transaction as its DDL. Filenames sort in application order.
func Migrate(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(724280140136)").Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE TABLE IF NOT EXISTS nlang_migrations (name text PRIMARY KEY)").Error; err != nil {
			return err
		}
		files, err := fs.Glob(migrations, "migrations/*.sql")
		if err != nil {
			return err
		}
		for _, file := range files {
			var applied bool
			if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM nlang_migrations WHERE name = ?)", file).Scan(&applied).Error; err != nil {
				return err
			}
			if applied {
				continue
			}
			sql, err := migrations.ReadFile(file)
			if err != nil {
				return err
			}
			if err := tx.Exec(string(sql)).Error; err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if err := tx.Exec("INSERT INTO nlang_migrations(name) VALUES (?)", file).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

package service

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/SideCloudGroup/NLang/app/model"
	"github.com/SideCloudGroup/NLang/internal/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func isolatedSchemaDB(t *testing.T, ctx context.Context) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("NLANG_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set NLANG_TEST_POSTGRES_DSN to test against PostgreSQL")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	root := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { root.Close() })
	// Concurrent requests need independent connections in the same private schema.
	schema := fmt.Sprintf("nlang_service_test_%x", time.Now().UnixNano())
	if _, err := root.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg.RuntimeParams["search_path"] = schema
	pool := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { pool.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPostgresConcurrentCandidates(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	db := isolatedSchemaDB(t, ctx)
	inputs := []model.EntrySource{{Abbr: "zzdxl", Value: "这种的想了"}, {Abbr: "zzdmb", Value: "这真得买吧"}}
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	type outcome struct {
		result model.CreateResult
		err    error
	}
	completed := make(chan outcome, 2)
	for _, in := range inputs {
		go func() {
			var result model.CreateResult
			err := db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
				// Both workers reserve separate database connections before either can start.
				ready <- struct{}{}
				select {
				case <-start:
				case <-ctx.Done():
					return ctx.Err()
				}
				var err error
				result, err = NewDictionaryService(conn).CreateWithCandidates(ctx, in.Abbr, in.Value)
				return err
			})
			completed <- outcome{result, err}
		}()
	}
	for range inputs {
		select {
		case <-ready:
		case failed := <-completed:
			t.Fatalf("acquire worker connection: %v", failed.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(start)
	created := map[model.EntrySource]bool{}
	var candidates []model.EntryCandidate
	for range inputs {
		response := <-completed
		if response.err != nil {
			t.Fatal(response.err)
		}
		entry := response.result.Entry
		created[model.EntrySource{ID: entry.ID, Abbr: entry.Abbr, Value: entry.Value}] = true
		candidates = append(candidates, response.result.Candidates...)
	}
	if len(candidates) != 1 || candidates[0].Abbr != "z" || candidates[0].Value != "这" ||
		candidates[0].SourceCount != 2 || len(candidates[0].Sources) != 2 {
		t.Fatalf("concurrent candidates: %+v", candidates)
	}
	for _, source := range candidates[0].Sources {
		if !created[source] {
			t.Fatalf("unexpected or repeated source %+v", source)
		}
		delete(created, source)
	}
	page, err := NewDictionaryService(db).List(ctx, "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 {
		t.Fatalf("stored %d entries; expected only the two sources", page.Total)
	}
	matches, err := NewDictionaryService(db).Lookup(ctx, "z", 10, 0)
	if err != nil || len(matches) != 0 {
		t.Fatalf("candidate already stored: %v, %v", matches, err)
	}
}

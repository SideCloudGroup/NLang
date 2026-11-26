package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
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

func TestPostgresConcurrentDerivation(t *testing.T) {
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
	var derived []model.EntryCandidate
	for range inputs {
		response := <-completed
		if response.err != nil {
			t.Fatal(response.err)
		}
		entry := response.result.Entry
		created[model.EntrySource{ID: entry.ID, Abbr: entry.Abbr, Value: entry.Value}] = true
		if len(response.result.Candidates) != 0 {
			t.Fatal("stored fragments reported as pending")
		}
		derived = append(derived, response.result.Derived...)
	}
	if len(derived) != 1 || derived[0].Abbr != "z" || derived[0].Value != "这" ||
		derived[0].SourceCount != 2 || len(derived[0].Sources) != 2 {
		t.Fatalf("concurrent derivation: %+v", derived)
	}
	for _, source := range derived[0].Sources {
		if !created[source] {
			t.Fatalf("unexpected or repeated source %+v", source)
		}
		delete(created, source)
	}
	svc := NewDictionaryService(db)
	page, err := svc.List(ctx, "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 {
		t.Fatalf("stored %d entries; expected both sources and their derived fragment", page.Total)
	}
	matches, err := svc.Lookup(ctx, "z", 10, 0)
	if err != nil || len(matches) != 1 || matches[0].Value != "这" {
		t.Fatalf("lookup after concurrent adds: %v, %v", matches, err)
	}
	for _, source := range derived[0].Sources {
		res, err := svc.ReconcileEntry(ctx, source.ID)
		if err != nil || len(res.Derived) != 0 {
			t.Fatalf("repeat derivation: %+v, %v", res, err)
		}
	}
	again, err := svc.Lookup(ctx, "z", 10, 0)
	if err != nil || len(again) != 1 || again[0] != matches[0] {
		t.Fatalf("reconciliation changed the existing entry: %+v -> %+v, %v", matches, again, err)
	}
}

func TestPostgresExistingDerivedMeaning(t *testing.T) {
	for _, tc := range []struct {
		name     string
		meanings []string
		wantNew  int
	}{
		{"exact match already exists", []string{"字", "这"}, 0},
		{"same abbreviation, different meaning", []string{"字"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc := NewDictionaryService(isolatedSchemaDB(t, ctx))
			for _, value := range tc.meanings {
				if _, err := svc.CreateWithCandidates(ctx, "z", value); err != nil {
					t.Fatal(err)
				}
			}
			before, err := svc.Lookup(ctx, "z", 10, 0)
			if err != nil || len(before) != len(tc.meanings) {
				t.Fatalf("seeded meanings: %+v, %v", before, err)
			}
			var added []model.EntryCandidate
			for _, in := range []model.EntrySource{{Abbr: "zzdxl", Value: "这种的想了"}, {Abbr: "zzdmb", Value: "这真得买吧"}} {
				res, err := svc.CreateWithCandidates(ctx, in.Abbr, in.Value)
				if err != nil {
					t.Fatal(err)
				}
				added = append(added, res.Derived...)
			}
			if len(added) != tc.wantNew || len(added) > 0 && (added[0].Abbr != "z" || added[0].Value != "这") {
				t.Fatalf("newly derived: %+v", added)
			}
			after, err := svc.Lookup(ctx, "z", 10, 0)
			if err != nil || len(after) != 2 {
				t.Fatalf("meanings after insertion: %+v, %v", after, err)
			}
			for _, existing := range before {
				if !slices.Contains(after, existing) {
					t.Fatalf("existing entry changed: %+v -> %+v", existing, after)
				}
			}
		})
	}
}

func TestPostgresDerivationRollsBackSource(t *testing.T) {
	ctx := t.Context()
	db := isolatedSchemaDB(t, ctx)
	svc := NewDictionaryService(db)
	first, err := svc.CreateWithCandidates(ctx, "zzdxl", "这种的想了")
	if err != nil {
		t.Fatal(err)
	}
	// Fail specifically during the INSERT of the derived row, after insertion of
	// the second source. Its SQLSTATE distinguishes this from unrelated failures.
	if err := db.Exec(`CREATE FUNCTION reject_fragment() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'synthetic derived write failure' USING ERRCODE = 'ZX101'; END; $$;
		CREATE TRIGGER reject_fragment BEFORE INSERT ON entries FOR EACH ROW
		WHEN (NEW.abbr = 'z' AND NEW.value = '这') EXECUTE FUNCTION reject_fragment();`).Error; err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateWithCandidates(ctx, "zzdmb", "这真得买吧")
	var pgErr interface{ SQLState() string }
	if !errors.As(err, &pgErr) || pgErr.SQLState() != "ZX101" {
		t.Fatalf("expected derived row trigger failure, got %v", err)
	}
	page, err := svc.List(ctx, "", 10, 0)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != first.ID {
		t.Fatalf("failed derived write left a partial change: %+v, %v", page, err)
	}
	if err := db.Exec("DROP TRIGGER reject_fragment ON entries").Error; err != nil {
		t.Fatal(err)
	}
	retry, err := svc.CreateWithCandidates(ctx, "zzdmb", "这真得买吧")
	if err != nil || len(retry.Derived) != 1 || retry.Derived[0].Value != "这" {
		t.Fatalf("retry after removing failure: %+v, %v", retry, err)
	}
}

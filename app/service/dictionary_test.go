package service

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/SideCloudGroup/NLang/app/model"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresReconcileSavedEntry(t *testing.T) {
	ctx := t.Context()
	db := isolatedSchemaDB(t, ctx)
	svc := NewDictionaryService(db)
	// Simulate imported or previously stored entries that bypassed derivation.
	save := func(abbr, value string) model.Entry {
		t.Helper()
		entry := model.Entry{Abbr: abbr, Value: value}
		if err := db.Create(&entry).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.First(&entry, entry.ID).Error; err != nil {
			t.Fatal(err)
		}
		return entry
	}
	first := save("zzdxl", "这种的想了")
	empty := func(id int64) {
		t.Helper()
		result, err := svc.ReconcileEntry(ctx, id)
		if err != nil || result.Derived == nil || len(result.Derived) != 0 || result.Candidates == nil || len(result.Candidates) != 0 {
			t.Fatalf("expected empty arrays, got %+v, %v", result, err)
		}
	}
	empty(first.ID)
	second := save("zzdmb", "这真得买吧")
	result, err := svc.ReconcileEntry(ctx, first.ID)
	want := []model.EntryCandidate{{
		Abbr: "z", Value: "这", SourceCount: 2,
		Sources: []model.EntrySource{entrySource(first), entrySource(second)},
	}}
	if err != nil || result.ID != first.ID || !result.UpdatedAt.Equal(first.UpdatedAt) || !reflect.DeepEqual(result.Derived, want) {
		t.Fatalf("unexpected reconciliation %+v, %v", result, err)
	}
	if matches, err := svc.Lookup(ctx, "z", 5, 0); err != nil || len(matches) != 1 || matches[0].Value != "这" {
		t.Fatalf("missing stored short word: %+v, %v", matches, err)
	}
	empty(first.ID)
	empty(second.ID)
	if err := svc.Delete(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReconcileEntry(ctx, second.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted entry: %v", err)
	}
	if _, err := svc.ReconcileEntry(ctx, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid entry id: %v", err)
	}
}

func TestPostgresStoresAllDerivedWords(t *testing.T) {
	ctx := t.Context()
	db := isolatedSchemaDB(t, ctx)
	svc := NewDictionaryService(db)
	han := []rune("一丁七万丈三上下不与丐丑专且丕世丘丙业丛东丝丞丢两严並丧个丫中丰串临丸丹为主丽举")
	var sources []model.Entry
	for _, ch := range han {
		sources = append(sources, model.Entry{Abbr: "ax", Value: string(ch) + "外"})
	}
	if err := db.Create(&sources).Error; err != nil {
		t.Fatal(err)
	}
	result, err := svc.CreateWithCandidates(ctx, strings.Repeat("a", len(han)), string(han))
	if err != nil || len(result.Derived) != len(han) || result.Candidates == nil || len(result.Candidates) != 0 {
		t.Fatalf("did not report all %d derived words: %+v, %v", len(han), result, err)
	}
	matches, err := svc.Lookup(ctx, "a", 100, 0)
	if err != nil || len(matches) != len(han) {
		t.Fatalf("stored %d of %d words: %v", len(matches), len(han), err)
	}
}

func TestPostgresDerivesOnlyFromOriginal(t *testing.T) {
	ctx := t.Context()
	db := isolatedSchemaDB(t, ctx)
	svc := NewDictionaryService(db)
	sources := []model.Entry{{Abbr: "xabz", Value: "前甲乙末"}, {Abbr: "ybcy", Value: "前乙丙末"}}
	if err := db.Create(&sources).Error; err != nil {
		t.Fatal(err)
	}
	result, err := svc.CreateWithCandidates(ctx, "abcd", "甲乙丙丁")
	if err != nil || len(result.Derived) != 2 || result.Derived[0].Abbr != "ab" || result.Derived[1].Abbr != "bc" {
		t.Fatalf("unexpected direct derivations: %+v, %v", result.Derived, err)
	}
	if matches, err := svc.Lookup(ctx, "b", 5, 0); err != nil || len(matches) != 0 {
		t.Fatalf("unexpected recursive derivation: %+v, %v", matches, err)
	}
}

func TestSegmentPaths(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		matches []string
		want    [][]string
	}{
		{"user example", "nsbsnlk", []string{"n", "sbs", "nlk"}, [][]string{{"n", "sbs", "nlk"}}},
		{"ambiguous", "你好呀", []string{"你好呀", "你好", "你", "好呀", "呀"}, [][]string{{"你好呀"}, {"你好", "呀"}, {"你", "好呀"}}},
		{"longest prefix is a dead end", "abcd", []string{"abc", "ab", "cd"}, [][]string{{"ab", "cd"}}},
		{"missing final character", strings.Repeat("a", 100) + "?", []string{"a", "aa", "aaa"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, truncated := segmentPaths(tt.text, runeBoundaries(tt.text), tt.matches)
			if truncated || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, truncated=%v, want %v", got, truncated, tt.want)
			}
		})
	}
	text := strings.Repeat("x", maxAbbrRunes)
	got, truncated := segmentPaths(text, runeBoundaries(text), []string{"x", "xx", "xxx"})
	if len(got) != maxCandidates || !truncated {
		t.Fatalf("unbounded result: %d paths, truncated=%v", len(got), truncated)
	}
	for _, path := range got {
		if strings.Join(path, "") != text {
			t.Fatalf("incomplete path %v", path)
		}
	}
}

func TestEntryValidation(t *testing.T) {
	entry, err := entryFields(" 🐉K ", " 奶龙king ")
	if err != nil || entry.Abbr != "🐉k" || entry.Value != "奶龙king" {
		t.Fatalf("normalized entry = %+v, %v", entry, err)
	}
	for _, bad := range []string{"   ", "x\x00", strings.Repeat("语", maxAbbrRunes+1)} {
		if _, err := entryFields(bad, "词"); !errors.Is(err, ErrInvalid) {
			t.Errorf("invalid abbreviation %q: %v", bad, err)
		}
	}
	if _, err := entryFields("x", strings.Repeat("词", maxValueRunes+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized meaning: %v", err)
	}
}

func TestSegmentResultLimits(t *testing.T) {
	paths := [][]string{{"aa"}, {"a", "a"}}
	values := make([]string, maxMeanings+1)
	for i := range values {
		values[i] = "释义"
	}
	result := segmentResult(paths, map[string][]string{"aa": values, "a": {"其他"}}, false)
	if !result.Truncated || len(result.Candidates) != 2 || len(result.Candidates[0].Pairs[0].Values) != maxMeanings {
		t.Fatalf("unexpected meaning limit %+v", result)
	}
	longPath := make([]string, maxAbbrRunes)
	for i := range longPath {
		longPath[i] = "a"
	}
	for i := range values {
		values[i] = strings.Repeat("龙", maxValueRunes)
	}
	result = segmentResult([][]string{longPath, longPath}, map[string][]string{"a": values[:maxMeanings]}, false)
	if !result.Truncated || len(result.Candidates) != 1 || len(result.Candidates[0].Pairs) != len(longPath) {
		t.Fatal("expected one complete path when meanings exceed the response budget")
	}
}

func TestPostgresDictionary(t *testing.T) {
	dsn := os.Getenv("NLANG_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set NLANG_TEST_POSTGRES_DSN to test against PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	migration, err := os.ReadFile("../../internal/database/migrations/001_entries.sql")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	err = db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		// Pin the session to its own temporary schema. Closing it removes all
		// fixtures, including the identity sequence and indexes from the migration.
		if err := conn.Exec("CREATE TEMP TABLE fixture_bootstrap (id integer)").Error; err != nil {
			return err
		}
		if err := conn.Exec("SET search_path TO pg_temp").Error; err != nil {
			return err
		}
		if err := conn.Exec(string(migration)).Error; err != nil {
			return err
		}
		s := NewDictionaryService(conn)
		for _, input := range [][2]string{{" N ", "你"}, {"n", "您"}, {"sbs", "是不是"}, {"nlk", "奶龙king"}} {
			if _, err := s.Create(ctx, input[0], input[1]); err != nil {
				return err
			}
		}
		if _, err := s.Create(ctx, "n", "你"); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate create: %v", err)
		}
		result, err := s.Segment(ctx, " NsBsNLK ")
		if err != nil {
			return err
		}
		if result.Truncated || len(result.Candidates) != 1 {
			t.Fatalf("unexpected candidates %+v", result)
		}
		pairs := result.Candidates[0].Pairs
		if len(pairs) != 3 || pairs[0].Token != "n" || !reflect.DeepEqual(pairs[0].Values, []string{"你", "您"}) ||
			pairs[1].Token != "sbs" || pairs[1].Values[0] != "是不是" || pairs[2].Token != "nlk" || pairs[2].Values[0] != "奶龙king" {
			t.Fatalf("unexpected pairs %+v", pairs)
		}
		entries, err := s.Lookup(ctx, "n", 1, 1)
		if err != nil || len(entries) != 1 || entries[0].Value != "您" {
			t.Fatalf("lookup %+v, %v", entries, err)
		}
		id := entries[0].ID
		if _, err := s.Update(ctx, id, "n", "你"); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate update: %v", err)
		}
		updated, err := s.Update(ctx, id, "N2", "您_好")
		if err != nil || updated.ID != id || updated.Abbr != "n2" || updated.CreatedAt.IsZero() {
			t.Fatalf("update %+v, %v", updated, err)
		}
		page, err := s.List(ctx, "_", 50, 0)
		if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != id {
			t.Fatalf("list %+v, %v", page, err)
		}
		if err := s.Delete(ctx, id); err != nil {
			return err
		}
		if err := s.Delete(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("repeat delete: %v", err)
		}
		if _, err := s.Update(ctx, id, "n", "您"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("update missing entry: %v", err)
		}
		// On a realistically sized dictionary PostgreSQL should probe the
		// abbreviation index, even with as few as one or two matching rows.
		if err := conn.Exec("INSERT INTO entries(abbr, value) SELECT 'w' || i, '词' FROM generate_series(1, 20000) AS i").Error; err != nil {
			return err
		}
		if err := conn.Exec("ANALYZE entries").Error; err != nil {
			return err
		}
		var plan []string
		if err := conn.Raw("EXPLAIN "+matchAbbreviations, pq.Array([]string{"n", "sbs", "nlk", "missing"})).Scan(&plan).Error; err != nil {
			return err
		}
		if !strings.Contains(strings.Join(plan, "\n"), "entries_abbr_value_key") {
			t.Fatalf("expected an indexed abbreviation lookup:\n%s", strings.Join(plan, "\n"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

package service

import (
	"slices"
	"strings"
	"testing"

	"github.com/SideCloudGroup/NLang/app/model"
)

func TestDeriveMaximalAlignedFragments(t *testing.T) {
	// The common three-character phrase starts at different offsets. Its final
	// character also occurs on its own, and must not become a second suggestion.
	entry := model.Entry{ID: 12, Abbr: "zabcqc", Value: "前甲乙丙后丙"}
	d := NewCandidateDeriver(entry)
	d.Add(model.Entry{ID: 1, Abbr: "abctc", Value: "甲乙丙它丙"})
	d.Add(model.Entry{ID: 2, Abbr: "xacq", Value: "新甲丙后"})
	got := d.Candidates()
	var pairs []string
	for _, c := range got {
		pairs = append(pairs, c.Abbr+"/"+c.Value)
	}
	want := []string{"abc/甲乙丙", "cq/丙后", "a/甲"}
	if !slices.Equal(pairs, want) {
		t.Fatalf("candidates = %v, want %v", pairs, want)
	}
	for _, c := range got {
		if c.SourceCount != 2 || len(c.Sources) != 2 || c.Sources[0] != entrySource(entry) {
			t.Fatalf("incorrect evidence for %+v", c)
		}
	}
}

func TestDeriveRequiresAlignedLettersAndHan(t *testing.T) {
	entry := model.Entry{ID: 20, Abbr: "ab", Value: "甲𠮷"}
	d := NewCandidateDeriver(entry)
	if !d.Eligible() {
		t.Fatal("expected a supplementary-plane Han character to align")
	}
	for _, item := range []model.Entry{
		entry,
		{ID: 1, Abbr: "ac", Value: "乙甲"}, // The same letter and character occur separately.
		{ID: 2, Abbr: "Aq", Value: "甲乙"}, // Normalization belongs to the caller.
		{ID: 3, Abbr: "a1", Value: "甲乙"},
		{ID: 4, Abbr: "aq", Value: "甲"},
		{ID: 5, Abbr: "aq", Value: "甲A"},
		{ID: 6, Abbr: "aq", Value: "甲。"},
		{ID: 7, Abbr: "cabx", Value: "新甲𠮷末"}, // The whole new word is shared.
	} {
		d.Add(item)
	}
	if got := d.Candidates(); len(got) != 0 {
		t.Fatalf("unexpected candidates: %+v", got)
	}
	d.Add(model.Entry{ID: 8, Abbr: "bu", Value: "𠮷末"})
	if got := d.Candidates(); len(got) != 1 || got[0].Value != "𠮷" {
		t.Fatalf("expected the single Han match, got %+v", got)
	}
	for _, item := range []model.Entry{
		{Abbr: "", Value: ""}, {Abbr: "a", Value: "甲"}, {Abbr: "aa", Value: "甲"},
		{Abbr: "é", Value: "甲乙"}, {Abbr: "a.", Value: "甲乙"}, {Abbr: "aa", Value: "甲１"},
	} {
		if NewCandidateDeriver(item).Eligible() {
			t.Errorf("unexpectedly eligible: %+v", item)
		}
	}
}

func TestDeriveFiltersStoredPairsInEitherOrder(t *testing.T) {
	for _, knownFirst := range []bool{true, false} {
		d := NewCandidateDeriver(model.Entry{ID: 20, Abbr: "abca", Value: "甲乙丙甲"})
		known := model.Entry{ID: 2, Abbr: "ab", Value: "甲乙"}
		support := model.Entry{ID: 3, Abbr: "abc", Value: "甲乙错"}
		if knownFirst {
			d.Add(known)
			d.Add(support)
		} else {
			known.ID = 4
			d.Add(support)
			d.Add(known)
		}
		if got := d.Candidates(); len(got) != 0 {
			t.Errorf("knownFirst=%v: got %+v", knownFirst, got)
		}
	}
}

func TestDeriveCountsDistinctSourcesAfterSampleLimit(t *testing.T) {
	d := NewCandidateDeriver(model.Entry{ID: 50, Abbr: "abab", Value: "甲乙甲乙"})
	for i, ch := range []rune("丙丁戊己庚辛") {
		source := model.Entry{ID: int64(i + 1), Abbr: "abcab", Value: "甲乙" + string(ch) + "甲乙"}
		d.Add(source)
		d.Add(source)
	}
	got := d.Candidates()
	if len(got) != 1 || got[0].Abbr != "ab" || got[0].SourceCount != 7 || len(got[0].Sources) != 4 {
		t.Fatalf("unexpected candidates or samples: %+v", got)
	}
	for i, wantID := range []int64{50, 1, 2, 3} {
		if got[0].Sources[i].ID != wantID {
			t.Errorf("sample %d = %+v, want ID %d", i, got[0].Sources[i], wantID)
		}
	}
}

func TestDeriveCapsCandidatesAfterSorting(t *testing.T) {
	han := []rune("一丁七万丈三上下不与丐丑专且丕世丘丙业丛东丝丞丢两严並丧个丫中丰串临丸丹为主丽举")
	d := NewCandidateDeriver(model.Entry{ID: 100, Abbr: strings.Repeat("a", len(han)), Value: string(han)})
	for i, ch := range han {
		d.Add(model.Entry{ID: int64(i + 1), Abbr: "ax", Value: string(ch) + "外"})
	}
	d.Add(model.Entry{ID: 80, Abbr: "ay", Value: "举末"})
	got := d.Candidates()
	if len(got) != maxDerivedCandidates || got[0].Value != "举" || got[0].SourceCount != 3 {
		t.Fatalf("unexpected ranked results: %+v", got)
	}
	for i := 2; i < len(got); i++ {
		if got[i-1].Value >= got[i].Value {
			t.Fatalf("tied results out of order: %+v", got)
		}
	}
}

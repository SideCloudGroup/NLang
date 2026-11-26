package service

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/SideCloudGroup/NLang/app/model"
)

const (
	maxDerivedCandidates = 32
	maxExistingExamples  = 3
)

type alignedWord struct {
	han []rune
	// Each ASCII letter precedes its Han character, so a substring starting
	// with a letter always starts at a pair boundary.
	pairs   string
	offsets []int
}

func alignEntry(entry model.Entry) alignedWord {
	if len(entry.Abbr) == 0 || len(entry.Abbr) > maxAbbrRunes {
		return alignedWord{}
	}
	han := []rune(entry.Value)
	if len(han) != len(entry.Abbr) {
		return alignedWord{}
	}
	var pairs strings.Builder
	pairs.Grow(len(entry.Abbr) + len(entry.Value))
	offsets := make([]int, 0, len(han)+1)
	for i, ch := range han {
		letter := entry.Abbr[i]
		if letter < 'a' || letter > 'z' || !unicode.Is(unicode.Han, ch) {
			return alignedWord{}
		}
		offsets = append(offsets, pairs.Len())
		pairs.WriteByte(letter)
		pairs.WriteRune(ch)
	}
	return alignedWord{han: han, pairs: pairs.String(), offsets: append(offsets, pairs.Len())}
}

// CandidateDeriver retains only fragments of the new entry while sources stream in.
type CandidateDeriver struct {
	entry      model.Entry
	word       alignedWord
	candidates map[string]*model.EntryCandidate // nil marks an already stored pair
	lastID     int64
}

func NewCandidateDeriver(entry model.Entry) *CandidateDeriver {
	return &CandidateDeriver{
		entry:      entry,
		word:       alignEntry(entry),
		candidates: make(map[string]*model.EntryCandidate),
	}
}

func (d *CandidateDeriver) Eligible() bool { return len(d.word.han) >= 2 }

type sharedSpan struct{ start, end int }

// Add accepts normalized database rows in ascending ID order.
func (d *CandidateDeriver) Add(source model.Entry) {
	if !d.Eligible() || source.ID == d.entry.ID || source.ID == d.lastID {
		return
	}
	d.lastID = source.ID
	other := alignEntry(source)
	if len(other.han) == 0 {
		return
	}
	if strings.Contains(d.word.pairs, other.pairs) {
		// The entire source is the maximal match and is already in the dictionary.
		d.candidates[other.pairs] = nil
		return
	}
	if strings.Contains(other.pairs, d.word.pairs) {
		return // The entire new entry is never a derived candidate.
	}

	// For each end in the new entry, only its longest common suffix can be
	// maximal. Descending source positions preserve the previous row of the DP.
	lengths := make([]int, len(other.han)+1)
	var spans []sharedSpan
	for i, ch := range d.word.han {
		longest := 0
		for j := len(other.han) - 1; j >= 0; j-- {
			if d.entry.Abbr[i] == source.Abbr[j] && ch == other.han[j] {
				lengths[j+1] = lengths[j] + 1
				longest = max(longest, lengths[j+1])
			} else {
				lengths[j+1] = 0
			}
		}
		if longest > 0 {
			spans = append(spans, sharedSpan{i + 1 - longest, i + 1})
		}
	}
	slices.SortFunc(spans, func(a, b sharedSpan) int {
		return cmp.Compare(b.end-b.start, a.end-a.start)
	})
	var maximal []string
	for _, span := range spans {
		key := d.word.pairs[d.word.offsets[span.start]:d.word.offsets[span.end]]
		if slices.ContainsFunc(maximal, func(longer string) bool { return strings.Contains(longer, key) }) {
			continue
		}
		maximal = append(maximal, key)
		candidate, seen := d.candidates[key]
		if seen && candidate == nil {
			continue
		}
		if !seen {
			candidate = &model.EntryCandidate{
				Abbr:        d.entry.Abbr[span.start:span.end],
				Value:       string(d.word.han[span.start:span.end]),
				SourceCount: 1,
				Sources:     []model.EntrySource{entrySource(d.entry)},
			}
			d.candidates[key] = candidate
		}
		candidate.SourceCount++
		if len(candidate.Sources) <= maxExistingExamples {
			candidate.Sources = append(candidate.Sources, entrySource(source))
		}
	}
}

func entrySource(entry model.Entry) model.EntrySource {
	return model.EntrySource{ID: entry.ID, Abbr: entry.Abbr, Value: entry.Value}
}

func (d *CandidateDeriver) Candidates() []model.EntryCandidate {
	result := make([]model.EntryCandidate, 0, len(d.candidates))
	for _, candidate := range d.candidates {
		if candidate != nil {
			result = append(result, *candidate)
		}
	}
	slices.SortFunc(result, func(a, b model.EntryCandidate) int {
		return cmp.Or(
			cmp.Compare(len(b.Abbr), len(a.Abbr)), cmp.Compare(b.SourceCount, a.SourceCount),
			strings.Compare(a.Abbr, b.Abbr), strings.Compare(a.Value, b.Value),
		)
	})
	return result[:min(len(result), maxDerivedCandidates)]
}

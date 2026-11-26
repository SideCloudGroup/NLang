package service

import (
	"context"
	"database/sql"
	"slices"

	"github.com/SideCloudGroup/NLang/app/model"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

const (
	maxCandidates     = 32
	maxMeanings       = 16
	maxCandidateBytes = 1 << 20
)

// Each probe is an equality lookup on the leading column of the
// (abbr, value) B-tree. Fetch only the existence of each abbreviation.
const matchAbbreviations = `
	SELECT probe.term
	FROM unnest(?::text[]) AS probe(term)
	CROSS JOIN LATERAL (
		SELECT 1 FROM entries WHERE abbr = probe.term LIMIT 1
	) AS hit`

func (s *DictionaryService) Segment(ctx context.Context, text string) (model.SegmentResult, error) {
	text, err := normalizedAbbr(text)
	if err != nil {
		return model.SegmentResult{}, err
	}
	result := model.SegmentResult{Candidates: []model.SegmentCandidate{}}
	boundaries := runeBoundaries(text)
	probes := substrings(text, boundaries)
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var matches []string
		err := tx.Raw(matchAbbreviations, pq.Array(probes)).Scan(&matches).Error
		if err != nil {
			return err
		}
		paths, truncated := segmentPaths(text, boundaries, matches)
		if len(paths) == 0 {
			return nil
		}

		// Load meanings only for abbreviations on a returned complete path.
		// Repeatable read keeps this second lookup consistent during edits.
		used := map[string]bool{}
		var tokens []string
		for _, path := range paths {
			for _, token := range path {
				if !used[token] {
					used[token] = true
					tokens = append(tokens, token)
				}
			}
		}
		var rows []struct{ Token, Value string }
		err = tx.Raw(`
			SELECT probe.term AS token, hit.value
			FROM unnest(?::text[]) AS probe(term)
			CROSS JOIN LATERAL (
				SELECT value FROM entries WHERE abbr = probe.term ORDER BY value LIMIT ?
			) AS hit
			ORDER BY probe.term, hit.value`, pq.Array(tokens), maxMeanings+1).Scan(&rows).Error
		if err != nil {
			return err
		}
		meanings := map[string][]string{}
		for _, row := range rows {
			meanings[row.Token] = append(meanings[row.Token], row.Value)
		}
		result = segmentResult(paths, meanings, truncated)
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return result, err
}

// Byte offsets at Unicode character boundaries let every probe share its input string.
func runeBoundaries(text string) []int {
	var boundaries []int
	for offset := range text {
		boundaries = append(boundaries, offset)
	}
	return append(boundaries, len(text))
}

func substrings(text string, boundaries []int) []string {
	seen := map[string]bool{}
	var result []string
	for i, start := range boundaries {
		for _, end := range boundaries[i+1:] {
			token := text[start:end]
			if !seen[token] {
				seen[token] = true
				result = append(result, token)
			}
		}
	}
	return result
}

func segmentPaths(text string, boundaries []int, matches []string) ([][]string, bool) {
	known := make(map[string]bool, len(matches))
	for _, token := range matches {
		known[token] = true
	}
	// Keep only edges with a complete suffix. A failed suffix is checked once,
	// even if exponentially many partial splits reach it.
	last := len(boundaries) - 1
	next := make([][]int, last+1)
	for i := last - 1; i >= 0; i-- {
		for end := last; end > i; end-- {
			if (end == last || len(next[end]) > 0) && known[text[boundaries[i]:boundaries[end]]] {
				next[i] = append(next[i], end)
			}
		}
	}
	var paths [][]string
	path := make([]string, 0, last)
	var visit func(int)
	visit = func(i int) {
		if i == last {
			paths = append(paths, slices.Clone(path))
			return
		}
		for _, end := range next[i] {
			path = append(path, text[boundaries[i]:boundaries[end]])
			visit(end)
			path = path[:len(path)-1]
			if len(paths) > maxCandidates {
				return
			}
		}
	}
	visit(0)
	if len(paths) > maxCandidates {
		return paths[:maxCandidates], true
	}
	return paths, false
}

func segmentResult(paths [][]string, meanings map[string][]string, truncated bool) model.SegmentResult {
	result := model.SegmentResult{Candidates: []model.SegmentCandidate{}, Truncated: truncated}
	remaining := maxCandidateBytes
	for _, path := range paths {
		pairs := make([]model.SegmentPair, 0, len(path))
		size := 0
		for _, token := range path {
			values := meanings[token]
			if len(values) > maxMeanings {
				result.Truncated = true
				values = values[:maxMeanings]
			}
			size += len(token)
			for _, value := range values {
				size += len(value)
			}
			pairs = append(pairs, model.SegmentPair{Token: token, Values: values})
		}
		// Always include one full path. Repeating a polysemous abbreviation can
		// otherwise duplicate large amounts of text across paths in the JSON.
		if len(result.Candidates) > 0 && size > remaining {
			result.Truncated = true
			break
		}
		result.Candidates = append(result.Candidates, model.SegmentCandidate{Pairs: pairs})
		remaining -= size
	}
	return result
}

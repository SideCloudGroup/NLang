package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/SideCloudGroup/NLang/app/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxAbbrRunes  = 128
	maxValueRunes = 512
)

var (
	ErrInvalid  = errors.New("输入无效")
	ErrConflict = errors.New("该缩写与释义已存在")
	ErrNotFound = errors.New("词条不存在")
)

type DictionaryService struct {
	db *gorm.DB
}

func NewDictionaryService(db *gorm.DB) *DictionaryService {
	return &DictionaryService{db: db}
}

func validText(s string, limit int) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= limit
}

func normalizedAbbr(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !validText(s, maxAbbrRunes) {
		return "", fmt.Errorf("%w：缩写应为 1 至 %d 个字符", ErrInvalid, maxAbbrRunes)
	}
	return s, nil
}

func entryFields(abbr, value string) (model.Entry, error) {
	abbr, err := normalizedAbbr(abbr)
	if err != nil {
		return model.Entry{}, err
	}
	value = strings.TrimSpace(value)
	if !validText(value, maxValueRunes) {
		return model.Entry{}, fmt.Errorf("%w：释义应为 1 至 %d 个字符", ErrInvalid, maxValueRunes)
	}
	return model.Entry{Abbr: abbr, Value: value}, nil
}

func validatePagination(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 {
		return fmt.Errorf("%w：limit 应为 1 至 100，offset 应为非负整数", ErrInvalid)
	}
	return nil
}

func (s *DictionaryService) Lookup(ctx context.Context, abbr string, limit, offset int) ([]model.Entry, error) {
	abbr, err := normalizedAbbr(abbr)
	if err != nil {
		return nil, err
	}
	if err := validatePagination(limit, offset); err != nil {
		return nil, err
	}
	entries := []model.Entry{}
	err = s.db.WithContext(ctx).Where("abbr = ?", abbr).Order("value").Limit(limit).Offset(offset).Find(&entries).Error
	return entries, err
}

func (s *DictionaryService) List(ctx context.Context, query string, limit, offset int) (model.Page, error) {
	query = strings.TrimSpace(query)
	if query != "" && !validText(query, maxValueRunes) {
		return model.Page{}, fmt.Errorf("%w：搜索条件最多 %d 个字符", ErrInvalid, maxValueRunes)
	}
	if err := validatePagination(limit, offset); err != nil {
		return model.Page{}, err
	}
	page := model.Page{Items: []model.Entry{}}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&model.Entry{})
		if query != "" {
			// strpos treats punctuation such as '%' and '_' literally.
			q = q.Where("strpos(abbr, ?) > 0 OR strpos(lower(value COLLATE \"default\"), lower(?)) > 0", strings.ToLower(query), query)
		}
		if err := q.Count(&page.Total).Error; err != nil {
			return err
		}
		return q.Order("updated_at DESC, id DESC").Limit(limit).Offset(offset).Find(&page.Items).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}

func (s *DictionaryService) Create(ctx context.Context, abbr, value string) (model.Entry, error) {
	entry, err := entryFields(abbr, value)
	if err != nil {
		return model.Entry{}, err
	}
	err = s.db.WithContext(ctx).Create(&entry).Error
	return entry, dictionaryWriteError(err)
}

func (s *DictionaryService) CreateWithCandidates(ctx context.Context, abbr, value string) (model.CreateResult, error) {
	result := model.CreateResult{Candidates: []model.EntryCandidate{}}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		entry, err := NewDictionaryService(tx).Create(ctx, abbr, value)
		if err != nil {
			return err
		}
		result.Entry = entry
		deriver := NewCandidateDeriver(entry)
		if !deriver.Eligible() {
			return nil
		}
		// Concurrent additions can support each other. Under READ COMMITTED the
		// second scan sees the first committed entry after acquiring this lock.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(724280140137)").Error; err != nil {
			return err
		}
		// Eligible meanings consist only of Han characters, so this character
		// class is literal. Every supporting entry shares at least one of them.
		rows, err := tx.Model(&model.Entry{}).Select("id, abbr, value").
			Where("id <> ? AND char_length(abbr) = char_length(value) AND value ~ ?", entry.ID, "["+entry.Value+"]").
			Order("id").Rows()
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var source model.Entry
			if err := rows.Scan(&source.ID, &source.Abbr, &source.Value); err != nil {
				return err
			}
			deriver.Add(source)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		result.Candidates = deriver.Candidates()
		return nil
	})
	return result, err
}

func (s *DictionaryService) Update(ctx context.Context, id int64, abbr, value string) (model.Entry, error) {
	if id <= 0 {
		return model.Entry{}, fmt.Errorf("%w：词条 ID 应为正整数", ErrInvalid)
	}
	entry, err := entryFields(abbr, value)
	if err != nil {
		return model.Entry{}, err
	}
	result := s.db.WithContext(ctx).Model(&entry).Where("id = ?", id).Clauses(clause.Returning{}).
		Updates(map[string]any{"abbr": entry.Abbr, "value": entry.Value})
	if result.Error != nil {
		return model.Entry{}, dictionaryWriteError(result.Error)
	}
	if result.RowsAffected == 0 {
		return model.Entry{}, ErrNotFound
	}
	return entry, nil
}

func (s *DictionaryService) Delete(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w：词条 ID 应为正整数", ErrInvalid)
	}
	result := s.db.WithContext(ctx).Delete(&model.Entry{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func dictionaryWriteError(err error) error {
	var pgErr interface{ SQLState() string }
	if errors.Is(err, gorm.ErrDuplicatedKey) || (errors.As(err, &pgErr) && pgErr.SQLState() == "23505") {
		return ErrConflict
	}
	return err
}

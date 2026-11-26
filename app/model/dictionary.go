package model

import "time"

type Entry struct {
	ID        int64     `gorm:"column:id;primaryKey" json:"id"`
	Abbr      string    `gorm:"column:abbr" json:"abbr"`
	Value     string    `gorm:"column:value" json:"value"`
	CreatedAt time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updated_at"`
}

func (Entry) TableName() string { return "entries" }

type Page struct {
	Items []Entry `json:"items"`
	Total int64   `json:"total"`
}

type SegmentPair struct {
	Token  string   `json:"token"`
	Values []string `json:"values"`
}

type SegmentCandidate struct {
	Pairs []SegmentPair `json:"pairs"`
}

type SegmentResult struct {
	Candidates []SegmentCandidate `json:"candidates"`
	Truncated  bool               `json:"truncated"`
}

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	RecommendationKindLibrary  = "library"
	RecommendationKindExternal = "external"

	recommendationsPrefKey  = "recommendations"
	maxRecommendationItems  = 24
	maxRecommendationsBytes = 64 << 10
)

type RecommendationItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Authors   string `json:"authors,omitempty"`
	Year      string `json:"year,omitempty"`
	Reason    string `json:"reason"`
	Badge     string `json:"badge,omitempty"`
	ZoteroKey string `json:"zoteroKey,omitempty"`
	DocID     string `json:"docId,omitempty"`
	BookKind  string `json:"bookKind,omitempty"`
	DOI       string `json:"doi,omitempty"`
	URL       string `json:"url,omitempty"`
	Source    string `json:"source,omitempty"`
}

type RecommendationSet struct {
	ProjectLabel string               `json:"projectLabel"`
	Summary      string               `json:"summary,omitempty"`
	Items        []RecommendationItem `json:"items"`
	UpdatedAt    int64                `json:"updatedAt,omitempty"`
}

func (s *Store) Recommendations(ctx context.Context) (*RecommendationSet, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT value_json FROM prefs WHERE key=?", recommendationsPrefKey).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var set RecommendationSet
	if err := json.Unmarshal(data, &set); err != nil {
		return nil, err
	}
	if set.Items == nil {
		set.Items = []RecommendationItem{}
	}
	return &set, nil
}

func (s *Store) SaveRecommendations(ctx context.Context, set RecommendationSet) (RecommendationSet, error) {
	set.ProjectLabel = strings.TrimSpace(set.ProjectLabel)
	set.Summary = strings.TrimSpace(set.Summary)
	if set.ProjectLabel == "" {
		return RecommendationSet{}, errors.New("recommendations require a projectLabel")
	}
	if len(set.Items) > maxRecommendationItems {
		return RecommendationSet{}, fmt.Errorf("recommendations may include at most %d items", maxRecommendationItems)
	}
	if set.UpdatedAt < 0 {
		return RecommendationSet{}, errors.New("invalid recommendations timestamp")
	}
	if set.UpdatedAt == 0 {
		set.UpdatedAt = time.Now().UnixMilli()
	}

	usedIDs := make(map[string]bool, len(set.Items))
	cleaned := make([]RecommendationItem, len(set.Items))
	for i, item := range set.Items {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID != "" {
			usedIDs[item.ID] = true
		}
		cleaned[i] = item
	}

	nextAuto := 1
	for i := range cleaned {
		item := &cleaned[i]
		item.Kind = strings.TrimSpace(item.Kind)
		item.Title = strings.TrimSpace(item.Title)
		item.Authors = strings.TrimSpace(item.Authors)
		item.Year = strings.TrimSpace(item.Year)
		item.Reason = strings.TrimSpace(item.Reason)
		item.Badge = strings.TrimSpace(item.Badge)
		item.ZoteroKey = strings.TrimSpace(item.ZoteroKey)
		item.DocID = strings.TrimSpace(item.DocID)
		item.BookKind = strings.TrimSpace(item.BookKind)
		item.DOI = strings.TrimSpace(item.DOI)
		item.URL = strings.TrimSpace(item.URL)
		item.Source = strings.TrimSpace(item.Source)

		if item.Title == "" || item.Reason == "" {
			return RecommendationSet{}, errors.New("recommendation item requires a title and reason")
		}
		switch item.Kind {
		case RecommendationKindLibrary:
			if item.ZoteroKey == "" && item.DocID == "" {
				return RecommendationSet{}, errors.New("library recommendation requires zoteroKey or docId")
			}
		case RecommendationKindExternal:
			item.DocID = ""
			item.BookKind = ""
		default:
			return RecommendationSet{}, errors.New("recommendation kind must be library or external")
		}
		if item.ID == "" {
			for {
				candidate := fmt.Sprintf("rec-%d", nextAuto)
				nextAuto++
				if !usedIDs[candidate] {
					item.ID = candidate
					usedIDs[candidate] = true
					break
				}
			}
		}
	}
	set.Items = cleaned

	data, err := json.Marshal(set)
	if err != nil {
		return RecommendationSet{}, err
	}
	if len(data) > maxRecommendationsBytes {
		return RecommendationSet{}, errors.New("recommendations exceed the 64 KiB limit")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO prefs(key, value_json, updated_at) VALUES(?,?,?)
	ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,updated_at=excluded.updated_at`,
		recommendationsPrefKey, string(data), set.UpdatedAt)
	if err != nil {
		return RecommendationSet{}, err
	}
	return set, nil
}

func (s *Store) ClearRecommendations(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM prefs WHERE key=?", recommendationsPrefKey)
	return err
}

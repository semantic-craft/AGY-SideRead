package mcpapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"agy-sideread/internal/store"
)

type noteDraftsInput struct {
	Op          string `json:"op" jsonschema:"list, upsert or delete"`
	DocID       string `json:"docId"`
	Offset      int    `json:"offset,omitempty" jsonschema:"For list, resume at the previous nextOffset if present."`
	DraftKey    string `json:"draftKey,omitempty"`
	ChapterHref string `json:"chapterHref,omitempty"`
	PayloadJSON string `json:"payloadJson,omitempty"`
	UpdatedAt   int64  `json:"updatedAt,omitempty"`
}

type noteDraft struct {
	DocID       string `json:"docId"`
	DraftKey    string `json:"draftKey"`
	ChapterHref string `json:"chapterHref"`
	PayloadJSON string `json:"payloadJson"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type noteDraftsOutput struct {
	OK         bool        `json:"ok"`
	Drafts     []noteDraft `json:"drafts,omitzero"`
	NextOffset int         `json:"nextOffset,omitempty"`
}

const noteDraftPageBytes = maxPayload - 1024 // Reserve the MCP envelope and list fields.

func (d noteDraft) wireSize() int {
	raw, _ := json.Marshal(d) // Only strings and an int64.
	return len(raw) + 1       // Include the array separator.
}

func (a *App) noteDrafts(ctx context.Context, in noteDraftsInput) (noteDraftsOutput, error) {
	var out noteDraftsOutput
	if strings.TrimSpace(in.DocID) == "" {
		return out, fmt.Errorf("%w: docId is required", ErrInvalidInput)
	}
	if _, err := a.lookup(ctx, in.DocID); err != nil {
		return out, err
	}
	var err error
	switch in.Op {
	case "list":
		if in.Offset < 0 {
			return out, fmt.Errorf("%w: offset must be nonnegative", ErrInvalidInput)
		}
		rows, err := a.store.ListNoteDrafts(ctx, in.DocID)
		if err != nil {
			return out, err
		}
		out.Drafts = []noteDraft{}
		remaining := noteDraftPageBytes
		for i := in.Offset; i < len(rows); i++ {
			draft := noteDraft(rows[i])
			remaining -= draft.wireSize()
			if remaining < 0 && len(out.Drafts) > 0 {
				out.NextOffset = i
				break
			}
			out.Drafts = append(out.Drafts, draft)
		}
	case "upsert":
		if in.UpdatedAt <= 0 {
			return out, fmt.Errorf("%w: updatedAt must be positive", ErrInvalidInput)
		}
		draft := noteDraft{
			DocID: in.DocID, DraftKey: in.DraftKey, ChapterHref: in.ChapterHref,
			PayloadJSON: in.PayloadJSON, UpdatedAt: in.UpdatedAt,
		}
		if draft.wireSize() > noteDraftPageBytes {
			return out, fmt.Errorf("%w: draft exceeds the MCP response size limit", ErrInvalidInput)
		}
		err = a.store.UpsertNoteDraft(ctx, store.NoteDraftRecord(draft))
	case "delete":
		if strings.TrimSpace(in.DraftKey) == "" {
			return out, fmt.Errorf("%w: draftKey is required", ErrInvalidInput)
		}
		err = a.store.DeleteNoteDraft(ctx, in.DocID, in.DraftKey)
	default:
		return out, fmt.Errorf("%w: op must be list, upsert or delete", ErrInvalidInput)
	}
	out.OK = err == nil
	return out, mapErr(err)
}

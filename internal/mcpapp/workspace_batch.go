package mcpapp

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"agy-sideread/internal/store"
)

type WorkspaceBatchInput = store.WorkspaceBatchInput
type WorkspaceBatchOutput = store.WorkspaceBatchOutput

func (a *App) workspaceBatch(ctx context.Context, in WorkspaceBatchInput) (WorkspaceBatchOutput, error) {
	var empty WorkspaceBatchOutput
	// Lookups must run outside the transaction since the store has one connection.
	if err := in.CheckBounds(); err != nil {
		return empty, mapErr(err)
	}
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return empty, err
	}
	if book.DocID != in.DocID {
		return empty, fmt.Errorf("%w: workspace requires the owning document ID", ErrInvalidInput)
	}
	checked := map[string]bool{"": true, book.DocID: true}
	in.Changes = slices.Clone(in.Changes)
	for i, change := range in.Changes {
		if change.After == nil {
			continue
		}
		card := *change.After
		card.ItemKey, err = cardItemKey(book, card.ItemKey)
		if err != nil {
			return empty, err
		}
		in.Changes[i].After = &card
		for _, anchor := range card.Anchors {
			if !checked[anchor.DocID] {
				if _, err := a.lookup(ctx, anchor.DocID); err != nil {
					return empty, err
				}
				checked[anchor.DocID] = true
			}
		}
	}

	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	out, err := a.store.ApplyWorkspaceBatch(ctx, in)
	if errors.Is(err, store.ErrWorkspaceReadOnly) {
		return empty, fmt.Errorf("%w: %w", ErrPolicyDenied, err)
	}
	return out, mapErr(err)
}

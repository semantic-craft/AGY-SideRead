package mcpapp

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	workspaceOnline       = 5 * time.Second
	workspaceTimeout      = 10 * time.Second
	workspaceRetention    = 5 * time.Minute
	workspacePanelLimit   = 16
	workspaceCommandLimit = 128
	workspaceResultLimit  = 64 << 10
	workspacePairBytes    = 1 << 20
)

var (
	workspacePanelID    = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	workspaceCommandID  = regexp.MustCompile("^[!-~]{1,64}$")
	errWorkspaceOffline = errors.New("workspace unavailable for this pairing and document")
)

type WorkspaceCommandInput struct {
	PanelID   string `json:"panelId" jsonschema:"Random pairing ID supplied by the open SideRead panel."`
	DocID     string `json:"docId" jsonschema:"Document currently displayed in that panel."`
	CommandID string `json:"commandId" jsonschema:"Unique ID of this operation (1-64 visible ASCII characters). Reuse to check status."`
	Command   string `json:"command,omitempty" jsonschema:"JSON object encoded as a string. Omit to query status without submitting."`
}

type WorkspaceCommandOutput struct {
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
}

func (o WorkspaceCommandOutput) HasUntrustedContent() bool { return o.Result != "" }

type WorkspaceChannelInput struct {
	PanelID   string `json:"panelId"`
	DocID     string `json:"docId"`
	Op        string `json:"op"`
	CommandID string `json:"commandId,omitempty"`
	Result    string `json:"result,omitempty"`
}

type WorkspaceChannelOutput struct {
	CommandID string `json:"commandId,omitempty"`
	Command   string `json:"command,omitempty"`
}

// Only the paired panel can open a mailbox. One command can be in flight per
// panel. Keep receipts for deduplication, never evicting one to admit a new ID.
type workspaceBroker struct {
	mu     sync.Mutex
	now    func() time.Time
	panels map[string]*workspacePanel
}

type workspacePanel struct {
	docID    string
	lastPoll time.Time
	closed   bool
	active   string
	bytes    int
	receipts map[string]*workspaceReceipt
}

type workspaceReceipt struct {
	command   string
	deadline  time.Time
	delivered bool
	result    string
}

// Called under the broker lock. A late poll cannot pick up an expired command.
// A delivered command blocks replacement even after timeout, until acknowledged.
func (b *workspaceBroker) lookup(id string) (*workspacePanel, time.Time) {
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	for key, panel := range b.panels {
		if now.Sub(panel.lastPoll) >= workspaceRetention {
			delete(b.panels, key)
		}
	}
	panel := b.panels[id]
	if panel != nil && panel.active != "" {
		entry := panel.receipts[panel.active]
		if !entry.delivered && !now.Before(entry.deadline) {
			panel.active = ""
		}
	}
	return panel, now
}

func validWorkspacePair(panelID, docID string) bool {
	return workspacePanelID.MatchString(panelID) && len(docID) <= 4096 && strings.TrimSpace(docID) != ""
}

func (a *App) workspaceCommand(ctx context.Context, in WorkspaceCommandInput) (WorkspaceCommandOutput, error) {
	var out WorkspaceCommandOutput
	if !validWorkspacePair(in.PanelID, in.DocID) || !workspaceCommandID.MatchString(in.CommandID) {
		return out, ErrInvalidInput
	}
	if in.Command != "" && (len(in.Command) > 32<<10 || !strings.HasPrefix(strings.TrimSpace(in.Command), "{") || !json.Valid([]byte(in.Command))) {
		return out, ErrInvalidInput
	}
	b := &a.workspace
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	panel, now := b.lookup(in.PanelID)
	if panel == nil || panel.closed || panel.docID != in.DocID {
		return out, errWorkspaceOffline
	}
	if entry := panel.receipts[in.CommandID]; entry != nil {
		if in.Command != "" && in.Command != entry.command {
			return out, errors.New("workspace command ID already used with different input")
		}
		if entry.result != "" {
			return WorkspaceCommandOutput{Status: "completed", Result: entry.result}, nil
		}
		if !now.Before(entry.deadline) {
			return WorkspaceCommandOutput{Status: "unconfirmed"}, nil
		}
		return WorkspaceCommandOutput{Status: "pending"}, nil
	}
	if in.Command == "" {
		return out, ErrNotFound
	}
	if now.Sub(panel.lastPoll) >= workspaceOnline {
		return out, errWorkspaceOffline
	}
	if panel.active != "" {
		return out, errors.New("workspace command already in flight")
	}
	// Reserve enough space for the receipt before delivering a command.
	if len(panel.receipts) >= workspaceCommandLimit || panel.bytes+len(in.Command)+workspaceResultLimit > workspacePairBytes {
		return out, errors.New("workspace pairing full; pair again")
	}
	panel.active = in.CommandID
	panel.bytes += len(in.Command)
	panel.receipts[in.CommandID] = &workspaceReceipt{command: in.Command, deadline: now.Add(workspaceTimeout)}
	return WorkspaceCommandOutput{Status: "pending"}, nil
}

func (a *App) workspaceChannel(ctx context.Context, in WorkspaceChannelInput) (WorkspaceChannelOutput, error) {
	var out WorkspaceChannelOutput
	if !validWorkspacePair(in.PanelID, in.DocID) {
		return out, ErrInvalidInput
	}
	switch in.Op {
	case "poll", "close":
		if in.CommandID != "" || in.Result != "" {
			return out, ErrInvalidInput
		}
	case "ack":
		if !workspaceCommandID.MatchString(in.CommandID) || in.Result == "" || len(in.Result) > workspaceResultLimit {
			return out, ErrInvalidInput
		}
	default:
		return out, ErrInvalidInput
	}
	b := &a.workspace
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	panel, now := b.lookup(in.PanelID)
	if panel == nil {
		if in.Op == "ack" || len(b.panels) >= workspacePanelLimit {
			return out, errWorkspaceOffline
		}
		if b.panels == nil {
			b.panels = make(map[string]*workspacePanel)
		}
		panel = &workspacePanel{docID: in.DocID, receipts: make(map[string]*workspaceReceipt)}
		b.panels[in.PanelID] = panel
	}
	if panel.docID != in.DocID || (panel.closed && in.Op != "close") {
		return out, errWorkspaceOffline
	}
	switch in.Op {
	case "close":
		// A delayed poll must not reopen a pairing after the panel closes.
		*panel = workspacePanel{docID: in.DocID, lastPoll: now, closed: true}
	case "poll":
		panel.lastPoll = now
		if entry := panel.receipts[panel.active]; entry != nil && !entry.delivered {
			entry.delivered = true
			entry.deadline = now.Add(workspaceTimeout)
			out = WorkspaceChannelOutput{CommandID: panel.active, Command: entry.command}
		}
	case "ack":
		entry := panel.receipts[in.CommandID]
		if entry == nil || !entry.delivered || (entry.result != "" && entry.result != in.Result) {
			return out, ErrInvalidInput
		}
		if entry.result == "" {
			entry.result = in.Result
			panel.bytes += len(in.Result)
			panel.active = ""
		}
	}
	return out, nil
}

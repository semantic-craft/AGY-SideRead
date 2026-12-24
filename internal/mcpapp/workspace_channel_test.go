package mcpapp

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

const workspaceTestPanel = "815daced-7534-4e53-b317-91e138b55405"

func TestWorkspacePairingDeliveryAndReceipts(t *testing.T) {
	a := new(App)
	ctx := t.Context()
	in := WorkspaceCommandInput{PanelID: workspaceTestPanel, DocID: "doc", CommandID: "snapshot-1", Command: `{"op":"snapshot"}`}
	poll := WorkspaceChannelInput{PanelID: in.PanelID, DocID: in.DocID, Op: "poll"}
	ack := WorkspaceChannelInput{PanelID: in.PanelID, DocID: in.DocID, Op: "ack", CommandID: in.CommandID, Result: `{"title":"test"}`}
	if _, err := a.workspaceCommand(ctx, in); !errors.Is(err, errWorkspaceOffline) {
		t.Fatal("accepted command without polling", err)
	}
	if out, err := a.workspaceChannel(ctx, poll); err != nil || out.CommandID != "" {
		t.Fatal(out, err)
	}
	wrong := in
	wrong.DocID = "other"
	if _, err := a.workspaceCommand(ctx, wrong); err == nil {
		t.Fatal("cross-document command")
	}
	for range 2 {
		if out, err := a.workspaceCommand(ctx, in); err != nil || out.Status != "pending" {
			t.Fatal(out, err)
		}
	}
	wrong = in
	wrong.Command = "{}"
	if _, err := a.workspaceCommand(ctx, wrong); err == nil {
		t.Fatal("reused ID for another operation")
	}
	if _, err := a.workspaceChannel(ctx, ack); err == nil {
		t.Fatal("ack before delivery")
	}
	other := poll
	other.DocID = "other"
	if _, err := a.workspaceChannel(ctx, other); err == nil {
		t.Fatal("cross-document delivery")
	}

	var wg sync.WaitGroup
	results := make(chan WorkspaceChannelOutput, 16)
	for range cap(results) {
		wg.Go(func() {
			out, err := a.workspaceChannel(ctx, poll)
			if err != nil {
				t.Error(err)
			}
			if out.CommandID != "" {
				results <- out
			}
		})
	}
	wg.Wait()
	if len(results) != 1 {
		t.Fatalf("delivered %d times", len(results))
	}
	if out := <-results; out.CommandID != in.CommandID || out.Command != in.Command {
		t.Fatal(out)
	}
	for range 2 {
		if _, err := a.workspaceChannel(ctx, ack); err != nil {
			t.Fatal(err)
		}
	}
	ack.Result = "changed"
	if _, err := a.workspaceChannel(ctx, ack); err == nil {
		t.Fatal("receipt overwritten")
	}
	for _, command := range []string{in.Command, ""} {
		in.Command = command
		out, err := a.workspaceCommand(ctx, in)
		if err != nil || out.Status != "completed" || out.Result != `{"title":"test"}` {
			t.Fatal(out, err)
		}
		result, err := buildToolResult(nil, maxPayload, out)
		if err != nil || result.Meta["untrustedContent"] != true || len(result.Content) != 2 {
			t.Fatal("missing trust banner", err)
		}
	}
	if out, err := a.workspaceChannel(ctx, poll); err != nil || out.CommandID != "" {
		t.Fatal(out, err)
	}
	closePanel := poll
	closePanel.Op = "close"
	if _, err := a.workspaceChannel(ctx, closePanel); err != nil {
		t.Fatal(err)
	}
	if _, err := a.workspaceChannel(ctx, poll); err == nil {
		t.Fatal("delayed poll reopened closed panel")
	}
	if _, err := a.workspaceCommand(ctx, in); err == nil {
		t.Fatal("closed panel leaked result")
	}
}

func TestWorkspaceTimeoutBeforeAndAfterDelivery(t *testing.T) {
	a := new(App)
	ctx := t.Context()
	now := time.Unix(100, 0)
	a.workspace.now = func() time.Time { return now }
	in := WorkspaceCommandInput{PanelID: workspaceTestPanel, DocID: "doc", CommandID: "first", Command: "{}"}
	poll := func() string {
		t.Helper()
		out, err := a.workspaceChannel(ctx, WorkspaceChannelInput{PanelID: in.PanelID, DocID: in.DocID, Op: "poll"})
		if err != nil {
			t.Fatal(err)
		}
		return out.CommandID
	}
	check := func(want string) {
		t.Helper()
		out, err := a.workspaceCommand(ctx, in)
		if err != nil || out.Status != want {
			t.Fatalf("want %s, got %+v, %v", want, out, err)
		}
	}
	poll()
	now = now.Add(workspaceOnline)
	if _, err := a.workspaceCommand(ctx, in); err == nil {
		t.Fatal("stale panel accepted command")
	}
	poll()
	check("pending")
	now = now.Add(workspaceTimeout)
	if poll() != "" {
		t.Fatal("expired command delivered")
	}
	check("unconfirmed")
	if poll() != "" {
		t.Fatal("retry revived expired command")
	}
	in.CommandID = "second"
	check("pending")
	if poll() != "second" {
		t.Fatal("missing next command")
	}
	now = now.Add(workspaceTimeout)
	check("unconfirmed")
	if poll() != "" {
		t.Fatal("redelivered unconfirmed command")
	}
	in.CommandID = "third"
	if _, err := a.workspaceCommand(ctx, in); err == nil {
		t.Fatal("overwrote unconfirmed command")
	}
	ack := WorkspaceChannelInput{PanelID: in.PanelID, DocID: in.DocID, Op: "ack", CommandID: "second", Result: "done"}
	if _, err := a.workspaceChannel(ctx, ack); err != nil {
		t.Fatal(err)
	}
	in.CommandID = "second"
	check("completed")
	in.CommandID = "third"
	check("pending")
	if _, err := a.workspaceChannel(ctx, ack); err != nil {
		t.Fatal(err)
	}
	if poll() != "third" {
		t.Fatal("stale ack cleared newer command")
	}
	now = now.Add(workspaceRetention)
	if _, err := a.workspaceCommand(ctx, in); err == nil || len(a.workspace.panels) != 0 {
		t.Fatal("stale pairing retained")
	}
}

func TestWorkspaceBounds(t *testing.T) {
	a := new(App)
	ctx := t.Context()
	poll := WorkspaceChannelInput{DocID: "doc", Op: "poll"}
	for i := range workspacePanelLimit + 1 {
		poll.PanelID = fmt.Sprintf("815daced-7534-4e53-b317-%012x", i)
		_, err := a.workspaceChannel(ctx, poll)
		if (err == nil) != (i < workspacePanelLimit) {
			t.Fatal(i, err)
		}
	}
	in := WorkspaceCommandInput{PanelID: "815daced-7534-4e53-b317-000000000000", DocID: "doc", Command: "{}"}
	for _, id := range []string{"", "abc\n", "中文", strings.Repeat("x", 65)} {
		in.CommandID = id
		if _, err := a.workspaceCommand(ctx, in); !errors.Is(err, ErrInvalidInput) {
			t.Fatal(id, err)
		}
	}
	in.CommandID = "id"
	for _, command := range []string{"bad", "null", "[1]", `{"data":"` + strings.Repeat("x", 32<<10) + `"}`} {
		in.Command = command
		if _, err := a.workspaceCommand(ctx, in); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("accepted invalid command", err)
		}
	}
}

func TestWorkspaceReceiptCapacityAndAckSize(t *testing.T) {
	a := new(App)
	ctx := t.Context()
	poll := WorkspaceChannelInput{PanelID: workspaceTestPanel, DocID: "doc", Op: "poll"}
	if _, err := a.workspaceChannel(ctx, poll); err != nil {
		t.Fatal(err)
	}
	in := WorkspaceCommandInput{PanelID: poll.PanelID, DocID: poll.DocID, Command: "{}"}
	ack := WorkspaceChannelInput{PanelID: poll.PanelID, DocID: poll.DocID, Op: "ack"}
	payload := strings.Repeat("x", workspaceResultLimit)
	for i := range workspacePairBytes / workspaceResultLimit {
		in.CommandID = fmt.Sprint(i)
		_, err := a.workspaceCommand(ctx, in)
		if i == workspacePairBytes/workspaceResultLimit-1 {
			if err == nil {
				t.Fatal("accepted a command without room for its receipt")
			}
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if out, err := a.workspaceChannel(ctx, poll); err != nil || out.CommandID != in.CommandID {
			t.Fatal(out, err)
		}
		ack.CommandID = in.CommandID
		ack.Result = payload + "x"
		if _, err := a.workspaceChannel(ctx, ack); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("oversized receipt accepted")
		}
		ack.Result = payload
		if _, err := a.workspaceChannel(ctx, ack); err != nil {
			t.Fatal(err)
		}
	}
	in.CommandID = "0"
	if out, err := a.workspaceCommand(ctx, in); err != nil || out.Result != payload {
		t.Fatal("lost receipt at capacity")
	}
}

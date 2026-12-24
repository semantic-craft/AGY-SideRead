package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"time"
)

// Command adapts the zfulltext passages JSON contract. A launcher may
// provision the query credential, but only for the hybrid subprocess.
type Command string

func (c Command) Search(ctx context.Context, p Publication, q, mode string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, string(c), "passages", "--item", p.Item, "--attachment", p.Attachment, "--sha256", p.SHA256, "--mode", mode, "--json", "--", q)
	var reply struct {
		OK   bool
		Data Result
	}
	var output boundedBuffer
	cmd.Stdout = &output
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return Result{}, errors.New("passage service unavailable")
	}
	if json.Unmarshal(output.buf.Bytes(), &reply) != nil || !reply.OK || len(reply.Data.Matches) > 1024 {
		return Result{}, errors.New("invalid passage response")
	}
	return reply.Data, nil
}

type boundedBuffer struct{ buf bytes.Buffer }

func (b *boundedBuffer) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > 16<<20 {
		return 0, errors.New("passage response too large")
	}
	return b.buf.Write(data)
}

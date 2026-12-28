package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/muesli/cancelreader"
)

// commandInput interrupts terminal and pipe reads without closing the caller's
// file. Keep the original file for TTY detection and Bubble Tea's own reader.
func commandInput(ctx context.Context, input io.Reader) (io.Reader, func(), error) {
	noop := func() {}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	switch input.(type) {
	case *bytes.Buffer, *bytes.Reader, *strings.Reader:
		return input, noop, nil
	}
	file, ok := input.(*os.File)
	if !ok || runtime.GOOS == "windows" {
		return contextReader{ctx, input}, noop, nil
	}
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	// Regular files and /dev/null cannot be registered with epoll.
	if info.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 && !isTerminalInput(file) {
		return input, noop, nil
	}
	reader, err := cancelreader.NewReader(file)
	if err != nil {
		return nil, nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		reader.Cancel()
		close(done)
	})
	return reader, func() {
		if !stop() {
			<-done
		}
		reader.Close()
	}, nil
}

// An arbitrary Reader has no interrupt operation. Isolate one pending Read
// from the caller's buffer and never start another one after cancellation.
// The owner must unblock that Read if its stream can block indefinitely.
type contextReader struct {
	ctx   context.Context
	input io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	data := make([]byte, min(len(p), 32*1024))
	done := make(chan struct{})
	var n int
	var err error
	go func() {
		n, err = r.input.Read(data)
		close(done)
	}()
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case <-done:
		return copy(p, data[:n]), err
	}
}

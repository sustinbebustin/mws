package commands

import (
	"bytes"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/sustinbebustin/mws/internal/ui"
)

// maxConcurrentRepos bounds how many native repos one command clones or sets
// up at once (ADR-0018): enough that a run takes about as long as its slowest
// repo, without opening a connection and starting a build for every optional
// repo of a large workspace together.
const maxConcurrentRepos = 4

// forEachLimited calls fn for every item, at most limit at a time, and
// returns once every call has.
func forEachLimited[T any](limit int, items []T, fn func(i int, item T)) {
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, item := range items {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			fn(i, item)
		})
	}
	wg.Wait()
}

// lockedReporter lets steps that run side by side share one Reporter: each
// message is passed on whole, one at a time, under mu.
type lockedReporter struct {
	mu *sync.Mutex
	r  Reporter
}

func (l lockedReporter) Heading(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.Heading(s)
}

func (l lockedReporter) OK(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.OK(s)
}

func (l lockedReporter) Done(s string, took time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.Done(s, took)
}

func (l lockedReporter) Info(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.Info(s)
}

func (l lockedReporter) Warn(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.Warn(s)
}

func (l lockedReporter) Fail(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.Fail(s)
}

func (l lockedReporter) Summary(title string, rows []ui.KV) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r.Summary(title, rows)
}

// prefixWriter writes each complete line it receives to out behind prefix,
// so the output of commands running side by side stays attributable. It holds
// an unfinished line until its newline arrives or Flush is called. mu
// serialises out across the writers that share it; one prefixWriter is not
// itself safe for concurrent Writes.
type prefixWriter struct {
	mu     *sync.Mutex
	out    io.Writer
	prefix string
	buf    []byte
}

func (w *prefixWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := w.buf[:i]
		w.buf = w.buf[i+1:]
		if err := w.writeLine(line); err != nil {
			return len(p), err
		}
	}
}

// Flush writes the unfinished line, if any, as a line of its own.
func (w *prefixWriter) Flush() error {
	if len(w.buf) == 0 {
		return nil
	}
	line := w.buf
	w.buf = nil
	return w.writeLine(line)
}

// writeLine writes one line behind the prefix. Of a line redrawn in place
// with carriage returns it keeps the last state, as a terminal would show it,
// so a redraw cannot overwrite the prefix.
func (w *prefixWriter) writeLine(line []byte) error {
	line = bytes.TrimSuffix(line, []byte("\r"))
	if i := bytes.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err := fmt.Fprintf(w.out, "%s%s\n", w.prefix, line)
	return err
}

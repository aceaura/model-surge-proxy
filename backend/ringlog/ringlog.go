// Package ringlog holds an in-memory, process-lifetime log ring. Entries are
// redacted at the single ingestion boundary, including standard-library logs.
package ringlog

import (
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/redact"
)

const (
	LevelInfo    = "info"
	LevelWarn    = "warn"
	LevelError   = "error"
	SourceServer = "server"
	SourceKernel = "kernel"
	capacity     = 2000
)

type Entry struct {
	Seq    int64     `json:"seq"`
	At     time.Time `json:"at"`
	Level  string    `json:"level"`
	Source string    `json:"source"`
	Msg    string    `json:"msg"`
}

var global = struct {
	sync.Mutex
	buf     []Entry
	nextSeq int64
}{buf: make([]Entry, 0, capacity), nextSeq: 1}

func Push(level, source, msg string) {
	if source == "" {
		source = SourceServer
	}
	if level == "" {
		level = LevelInfo
	}
	global.Lock()
	defer global.Unlock()
	entry := Entry{Seq: global.nextSeq, At: time.Now().UTC(), Level: level, Source: source, Msg: redact.Text(msg)}
	global.nextSeq++
	if len(global.buf) == capacity {
		copy(global.buf, global.buf[1:])
		global.buf = global.buf[:len(global.buf)-1]
	}
	global.buf = append(global.buf, entry)
}

// Query returns entries newer than after. Empty level/source disable those
// filters. A non-positive limit uses 200; values over 1000 are capped. Next is
// the last returned sequence, or after when no entry matched.
func Query(after int64, level, source string, limit int) (entries []Entry, next int64) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	global.Lock()
	defer global.Unlock()
	entries = make([]Entry, 0, min(limit, 64))
	next = after
	for _, entry := range global.buf {
		if entry.Seq <= after || (level != "" && entry.Level != level) || (source != "" && entry.Source != source) {
			continue
		}
		entries = append(entries, entry)
		next = entry.Seq
		if len(entries) == limit {
			break
		}
	}
	return entries, next
}

func Since(since int64) []Entry {
	global.Lock()
	defer global.Unlock()
	entries := make([]Entry, 0, len(global.buf))
	for _, entry := range global.buf {
		if entry.Seq > since {
			entries = append(entries, entry)
		}
	}
	return entries
}

func LastSeq() int64 {
	global.Lock()
	defer global.Unlock()
	return global.nextSeq - 1
}

// Clear empties the ring without rewinding sequence numbers, so existing
// polling cursors remain valid.
func Clear() {
	global.Lock()
	global.buf = global.buf[:0]
	global.Unlock()
}

type stdWriter struct {
	sync.Mutex
	partial string
}

var std = &stdWriter{}

func CaptureStdLog() {
	log.SetFlags(log.LstdFlags)
	log.SetOutput(io.MultiWriter(os.Stderr, std))
}

const stdTimeLayout = "2006/01/02 15:04:05"

func (w *stdWriter) Write(p []byte) (int, error) {
	w.Lock()
	defer w.Unlock()
	w.partial += string(p)
	for {
		head, tail, found := strings.Cut(w.partial, "\n")
		if !found {
			break
		}
		w.partial = tail
		w.ingest(head)
	}
	return len(p), nil
}

func (w *stdWriter) ingest(line string) {
	line = strings.TrimRight(strings.TrimSuffix(line, "\n"), "\r")
	if line == "" {
		return
	}
	msg := line
	if len(line) >= len(stdTimeLayout)+1 {
		if _, err := time.ParseInLocation(stdTimeLayout, line[:len(stdTimeLayout)], time.Local); err == nil {
			msg = strings.TrimLeft(line[len(stdTimeLayout):], " ")
		}
	}
	Push(levelOf(msg), SourceServer, msg)
}

func levelOf(msg string) string {
	switch {
	case strings.HasPrefix(msg, "warn:"), strings.HasPrefix(msg, "WARN:"):
		return LevelWarn
	case strings.HasPrefix(msg, "error:"), strings.HasPrefix(msg, "ERROR:"), strings.HasPrefix(msg, "fatal:"):
		return LevelError
	default:
		return LevelInfo
	}
}

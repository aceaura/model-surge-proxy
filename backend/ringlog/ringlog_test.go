package ringlog

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/redact"
)

func TestRingOverwritePaginationAndFilters(t *testing.T) {
	Clear()
	base := LastSeq()
	for i := 0; i < capacity+5; i++ {
		Push(LevelInfo, SourceServer, fmt.Sprintf("message-%d", i))
	}
	entries, next := Query(base, "", "", 10)
	if all := Since(base); len(all) != capacity {
		t.Fatalf("Since returned %d entries, want full %d-entry ring", len(all), capacity)
	}
	if len(entries) != 10 || entries[0].Msg != "message-5" || entries[0].Seq != base+6 {
		t.Fatalf("oldest entries were not overwritten correctly: first=%+v len=%d", entries[0], len(entries))
	}
	if next != entries[len(entries)-1].Seq {
		t.Fatalf("next=%d last=%d", next, entries[len(entries)-1].Seq)
	}
	second, _ := Query(next, "", "", 10)
	if len(second) != 10 || second[0].Seq <= next {
		t.Fatalf("invalid second page: %+v", second)
	}

	Push(LevelError, SourceKernel, "kernel failure")
	filtered, _ := Query(base, LevelError, SourceKernel, 100)
	if len(filtered) != 1 || filtered[0].Msg != "kernel failure" {
		t.Fatalf("filtered entries=%+v", filtered)
	}
}

func TestPushRedactsBeforeStoring(t *testing.T) {
	Clear()
	base := LastSeq()
	const secret = "ringlog-password-value"
	redact.Register(secret)
	defer redact.Unregister(secret)
	Push(LevelWarn, "kernel", "failed https://u:"+secret+"@example.com/private?token="+secret)
	entries, _ := Query(base, "", "", 10)
	if len(entries) != 1 {
		t.Fatalf("entries=%+v", entries)
	}
	if strings.Contains(entries[0].Msg, secret) || strings.Contains(entries[0].Msg, "private") {
		t.Fatalf("entry was not redacted: %+v", entries[0])
	}
}

func TestStandardLogIngestAndClearCursor(t *testing.T) {
	Clear()
	std.ingest("2026/01/02 03:04:05 error: ordinary failure")
	entries, next := Query(0, LevelError, SourceServer, 10)
	if len(entries) == 0 || entries[len(entries)-1].Msg != "error: ordinary failure" {
		t.Fatalf("standard log was not ingested: %+v", entries)
	}
	Clear()
	Push(LevelInfo, "", "after-clear-"+strconv.FormatInt(next, 10))
	entries, _ = Query(next, "", "", 10)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Msg, "after-clear-") {
		t.Fatalf("clear rewound or lost cursor: %+v", entries)
	}
}

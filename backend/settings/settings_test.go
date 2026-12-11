package settings

import (
	"context"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
)

type memoryStore struct {
	value Settings
	puts  int
}

func (m *memoryStore) Get(context.Context) (Settings, error) { return m.value, nil }
func (m *memoryStore) Put(_ context.Context, value Settings) error {
	m.value = value
	m.puts++
	return nil
}

func TestServiceDefaultsAndPersistence(t *testing.T) {
	repo := &memoryStore{}
	service := NewService(repo, "https://default.example/204", 17890, 17999)
	value, err := service.Get(context.Background())
	if err != nil || value.TestURL != "https://default.example/204" {
		t.Fatalf("default settings = %+v, %v", value, err)
	}
	if value.EgressPortMin != 17890 || value.EgressPortMax != 17999 {
		t.Fatalf("default port range = %+v", value)
	}
	if err := service.Put(context.Background(), Settings{AdvertiseHost: " [::1] ", TestURL: " http://test.local/204 "}); err != nil {
		t.Fatal(err)
	}
	if repo.value.AdvertiseHost != "[::1]" || repo.value.TestURL != "http://test.local/204" || repo.puts != 1 {
		t.Fatalf("persisted settings = %+v, puts=%d", repo.value, repo.puts)
	}
	if repo.value.EgressPortMin != 17890 || repo.value.EgressPortMax != 17999 {
		t.Fatalf("partial put must keep default port range: %+v", repo.value)
	}
	if err := service.Put(context.Background(), Settings{}); err != nil {
		t.Fatal(err)
	}
	if repo.value.TestURL != "https://default.example/204" {
		t.Fatalf("empty test URL did not use default: %+v", repo.value)
	}
	testURL, err := service.TestURL(context.Background())
	if err != nil || testURL != repo.value.TestURL {
		t.Fatalf("TestURL = %q, %v", testURL, err)
	}
}

func TestPortRangePersistenceAndValidation(t *testing.T) {
	repo := &memoryStore{}
	service := NewService(repo, "https://default.example/204", 17890, 17999)
	if err := service.Put(context.Background(), Settings{EgressPortMin: 18000, EgressPortMax: 18010}); err != nil {
		t.Fatal(err)
	}
	if repo.value.EgressPortMin != 18000 || repo.value.EgressPortMax != 18010 {
		t.Fatalf("port range not persisted: %+v", repo.value)
	}
	// A later update without the range keeps the stored one.
	if err := service.Put(context.Background(), Settings{AdvertiseHost: "proxy.example.com"}); err != nil {
		t.Fatal(err)
	}
	if repo.value.EgressPortMin != 18000 || repo.value.EgressPortMax != 18010 {
		t.Fatalf("stored port range was wiped: %+v", repo.value)
	}
	for _, bad := range []Settings{
		{EgressPortMin: 18010, EgressPortMax: 18000},
		{EgressPortMin: 0, EgressPortMax: 18000},
		{EgressPortMin: 18000, EgressPortMax: 70000},
	} {
		if err := service.Put(context.Background(), bad); apperr.CodeOf(err) != apperr.InvalidRequest {
			t.Errorf("Put range %+v = %v", bad, err)
		}
	}
}

func TestValidation(t *testing.T) {
	for _, host := range []string{"", "proxy.example.com", "127.0.0.1", "::1", "[2001:db8::1]"} {
		if err := ValidateHost(host); err != nil {
			t.Errorf("ValidateHost(%q) = %v", host, err)
		}
	}
	for _, host := range []string{"https://example.com", "example.com/path", "user@example.com", "example.com:443", "bad host", "[bad]"} {
		if err := ValidateHost(host); apperr.CodeOf(err) != apperr.InvalidRequest {
			t.Errorf("ValidateHost(%q) = %v", host, err)
		}
	}
	service := NewService(&memoryStore{}, "https://default.example/204", 17890, 17999)
	for _, testURL := range []string{"://bad", "ftp://example.com/file", "example.com/no-scheme"} {
		if err := service.Put(context.Background(), Settings{TestURL: testURL}); apperr.CodeOf(err) != apperr.InvalidRequest {
			t.Errorf("Put test_url %q = %v", testURL, err)
		}
	}
}

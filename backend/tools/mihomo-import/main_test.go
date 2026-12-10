package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPruneBoundariesAndDoubleStar(t *testing.T) {
	rules, err := parsePrune(pruneManifest)
	if err != nil {
		t.Fatalf("parse embedded prune manifest: %v", err)
	}
	for _, path := range []string{"rules", "rules/domain/domain.go", "listener/tun", "hub/route/api.go"} {
		if !pruned(path, true, rules) {
			t.Errorf("%q was not pruned", path)
		}
	}
	for _, path := range []string{"rulesExtra", "rules_extra/domain.go", "listener/tunnel.go", "config/match_rule.go"} {
		if pruned(path, false, rules) {
			t.Errorf("path boundary over-pruned %q", path)
		}
	}
	for _, path := range []string{"root_android.go", "nested/root_ios.go", "a/b/file_android.go"} {
		if !pruned(path, false, rules) {
			t.Errorf("double-star platform rule did not prune %q", path)
		}
	}
	if globMatch("listener/*_test.go", "listener/nested/parser_test.go") {
		t.Fatal("single star crossed a path separator")
	}
	if _, err := parsePrune("rules\n"); err == nil {
		t.Fatal("manifest line without a reason was accepted")
	}
}

func TestCopyPrunedSkipsOnlyExactSubtrees(t *testing.T) {
	source, dest := t.TempDir(), t.TempDir()
	writeImportFixture(t, source, "rules/domain.go", "package rules\n")
	writeImportFixture(t, source, "rulesExtra/keep.go", "package rulesExtra\n")
	writeImportFixture(t, source, "root_android.go", "package fixture\n")
	writeImportFixture(t, source, ".git/config", "not source\n")
	writeImportFixture(t, source, "config/match_rule.go", "package config\n")
	rules, err := parsePrune(pruneManifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyPruned(source, dest, rules); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"rules/domain.go", "root_android.go", ".git/config"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(path))); !os.IsNotExist(err) {
			t.Errorf("pruned file %q exists or stat failed unexpectedly: %v", path, err)
		}
	}
	for _, path := range []string{"rulesExtra/keep.go", "config/match_rule.go"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(path))); err != nil {
			t.Errorf("retained file %q: %v", path, err)
		}
	}
}

func TestRewriteTreeIncludesTestsBuildTagsAndLinknameOnlyFiles(t *testing.T) {
	root := t.TempDir()
	writeImportFixture(t, root, "config/config.go", `//go:build linux
package config
import _ "github.com/metacubex/mihomo/rules"
//go:linkname local github.com/metacubex/mihomo/config.target
func local()
`)
	writeImportFixture(t, root, "config/config_test.go", `package config
import _ "github.com/metacubex/mihomo/adapter"
`)
	writeImportFixture(t, root, "config/linkname.go", `package config
//go:linkname local github.com/metacubex/mihomo/config.target
func local()
`)
	if err := rewriteTree(root); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"config/config.go", "config/config_test.go", "config/linkname.go"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Contains(text, upstreamModule) || !strings.Contains(text, kernelModule) {
			t.Errorf("%s was not fully rewritten:\n%s", path, text)
		}
	}
	data, _ := os.ReadFile(filepath.Join(root, "config", "config.go"))
	if !strings.Contains(string(data), "//go:build linux") {
		t.Fatal("build constraint was lost")
	}
}

func TestDependencyClosureIgnoresTestOnlyImports(t *testing.T) {
	root := t.TempDir()
	writeImportFixture(t, root, "config/config.go", `package config
import _ "github.com/aceaura/model-surge-proxy/backend/kernel/keep"
`)
	writeImportFixture(t, root, "config/config_test.go", `package config
import _ "github.com/aceaura/model-surge-proxy/backend/kernel/rules"
`)
	writeImportFixture(t, root, "keep/keep.go", "package keep\n")
	writeImportFixture(t, root, "rules/rules.go", "package rules\n")
	writeImportFixture(t, root, "testonly/testonly_test.go", `package testonly
import _ "github.com/aceaura/model-surge-proxy/backend/kernel/rules"
`)
	if err := pruneDependencyClosure(root); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"rules", "testonly"} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("test-only dependency %q was retained: %v", path, err)
		}
	}
	for _, path := range []string{"config/config.go", "config/config_test.go", "keep/keep.go"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("reachable file %q was removed: %v", path, err)
		}
	}
}

func writeImportFixture(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

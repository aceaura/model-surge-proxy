// Command mihomo-import produces the mechanical vendor/mihomo source tree.
// Local proxy fixes belong on main and are intentionally not hidden in overlays.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	upstreamModule = "github.com/metacubex/mihomo"
	proxyModule    = "github.com/aceaura/model-surge-proxy/backend"
	kernelModule   = proxyModule + "/kernel"
)

//go:embed prune.txt
var pruneManifest string

type options struct {
	tag, commit, dest, source, repository string
	skipBuild                             bool
}

type moduleJSON struct {
	Module  struct{ Path string }
	Go      string
	Require []struct {
		Path, Version string
		Indirect      bool
	}
	Replace []struct {
		Old struct{ Path, Version string }
		New struct{ Path, Version string }
	}
}

func main() {
	var o options
	flag.StringVar(&o.tag, "tag", "", "Mihomo tag, for example v1.19.34 (required)")
	flag.StringVar(&o.commit, "commit", "", "full commit ID that the tag must resolve to (required)")
	flag.StringVar(&o.dest, "dest", "backend/kernel", "destination kernel directory")
	flag.StringVar(&o.source, "source", "", "offline source archive checkout; skips clone and commit verification")
	flag.StringVar(&o.repository, "repository", "https://github.com/MetaCubeX/mihomo.git", "upstream git repository")
	flag.BoolVar(&o.skipBuild, "skip-build", false, "skip final go build (needed before local pruning fixes are merged)")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "mihomo-import:", err)
		os.Exit(1)
	}
}

func run(o options) error {
	if o.tag == "" || len(o.commit) != 40 {
		return errors.New("--tag and a full 40-character --commit are required")
	}
	if _, err := hexCommit(o.commit); err != nil {
		return err
	}
	dest, err := filepath.Abs(o.dest)
	if err != nil {
		return err
	}
	if filepath.Base(dest) != "kernel" || filepath.Base(filepath.Dir(dest)) != "backend" {
		return errors.New("--dest must name a backend/kernel directory")
	}
	backend := filepath.Dir(dest)
	if err := os.MkdirAll(backend, 0o755); err != nil {
		return err
	}

	source := o.source
	if source == "" {
		tmp, err := os.MkdirTemp("", "mihomo-import-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		source = filepath.Join(tmp, "source")
		for _, args := range [][]string{
			{"clone", "--depth", "1", "--branch", o.tag, "--", o.repository, source},
			{"-C", source, "rev-parse", "HEAD^{commit}"},
		} {
			cmd := exec.Command("git", args...)
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("git %s: %w: %s", args[0], err, bytes.TrimSpace(out))
			}
			if args[0] == "-C" && !strings.EqualFold(strings.TrimSpace(string(out)), o.commit) {
				return fmt.Errorf("tag resolves to %s, not required commit %s", strings.TrimSpace(string(out)), o.commit)
			}
		}
	} else {
		fmt.Fprintln(os.Stderr, "warning: offline --source bypasses git commit verification; use only an archive of the pinned commit")
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	if st, err := os.Stat(filepath.Join(source, "go.mod")); err != nil || st.IsDir() {
		return fmt.Errorf("source is not a Mihomo checkout: %w", err)
	}

	rules, err := parsePrune(pruneManifest)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".kernel-import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	fmt.Println("copying and pruning source")
	if err := copyPruned(source, stage, rules); err != nil {
		return err
	}
	fmt.Println("rewriting imports with go/ast")
	if err := rewriteTree(stage); err != nil {
		return err
	}
	if err := writeVersion(stage, strings.TrimPrefix(o.tag, "v"), time.Now().UTC()); err != nil {
		return err
	}
	fmt.Println("pruning packages outside the proxy entry-point dependency closure")
	if err := pruneDependencyClosure(stage); err != nil {
		return err
	}
	if err := writeMetadata(stage, source, o, rules); err != nil {
		return err
	}
	if err := mergeGoMod(backend, filepath.Join(source, "go.mod")); err != nil {
		return err
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	if !o.skipBuild {
		cmd := exec.Command("go", "build", "./kernel/...")
		cmd.Dir = backend
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("go build ./kernel/...: %w\n%s\nmerge the registered local pruning fixes from main, then rebuild", err, out)
		}
	}
	fmt.Println("imported", o.tag, o.commit, "into", dest)
	return nil
}

func hexCommit(s string) (string, error) {
	if len(s) != 40 {
		return "", errors.New("invalid commit")
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return "", errors.New("--commit must be hexadecimal")
		}
	}
	return strings.ToLower(s), nil
}

type pruneRule struct{ pattern, reason string }

func parsePrune(data string) ([]pruneRule, error) {
	var rules []pruneRule
	for lineNo, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.Contains(line, "#") {
			return nil, fmt.Errorf("prune.txt:%d: path and # reason required", lineNo+1)
		}
		rules = append(rules, pruneRule{pattern: fields[0], reason: strings.TrimSpace(strings.SplitN(line, "#", 2)[1])})
	}
	return rules, nil
}

func pruned(rel string, isDir bool, rules []pruneRule) bool {
	rel = filepath.ToSlash(rel)
	for _, rule := range rules {
		if rel == rule.pattern || strings.HasPrefix(rel, strings.TrimSuffix(rule.pattern, "/")+"/") {
			return true
		}
		if strings.Contains(rule.pattern, "*") && globMatch(rule.pattern, rel) {
			return true
		}
	}
	return false
}

func globMatch(pattern, name string) bool {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					// A double-star directory may match zero directories, so
					// **/*_ios.go also covers a root-level source file.
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	b.WriteByte('$')
	ok, _ := regexp.MatchString(b.String(), name)
	return ok
}

func copyPruned(source, dest string, rules []pruneRule) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil || rel == "." {
			return err
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		if pruned(rel, entry.IsDir(), rules) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

func copyFile(source, dest string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func rewriteTree(root string) error {
	fset := token.NewFileSet()
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		changed := false
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if importPath == upstreamModule || strings.HasPrefix(importPath, upstreamModule+"/") {
				suffix := strings.TrimPrefix(importPath, upstreamModule)
				spec.Path.Value = strconv.Quote(kernelModule + suffix)
				changed = true
			}
		}
		var data []byte
		if changed {
			var out bytes.Buffer
			if err := format.Node(&out, fset, file); err != nil {
				return err
			}
			data = out.Bytes()
		} else {
			data, err = os.ReadFile(path)
			if err != nil {
				return err
			}
		}
		// go:linkname targets are not imports and must follow the module rename
		// even in files that have no upstream imports of their own.
		rewritten := bytes.ReplaceAll(data, []byte(upstreamModule), []byte(kernelModule))
		if !changed && bytes.Equal(rewritten, data) {
			return nil
		}
		return os.WriteFile(path, rewritten, 0o644)
	})
}

func writeVersion(root, version string, now time.Time) error {
	path := filepath.Join(root, "constant", "version.go")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	versionRE := regexp.MustCompile(`Version\s*=\s*"[^"]*"`)
	buildRE := regexp.MustCompile(`BuildTime\s*=\s*"[^"]*"`)
	if !versionRE.MatchString(text) || !buildRE.MatchString(text) {
		return errors.New("constant/version.go no longer has the expected Version and BuildTime assignments")
	}
	text = versionRE.ReplaceAllString(text, `Version = "`+version+`"`)
	text = buildRE.ReplaceAllString(text, `BuildTime = "`+now.Format(time.RFC3339)+`"`)
	return os.WriteFile(path, []byte(text), 0o644)
}

func pruneDependencyClosure(root string) error {
	entries := []string{"config", "hub/executor", "common/convert", "log", "constant", "adapter", "adapter/provider", "adapter/outboundgroup", "tunnel", "listener", "listener/mixed", "ntp"}
	imports := map[string][]string{}
	packages := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		packages[pkg] = true
		// Runtime reachability must not be expanded by upstream test-only
		// dependencies. Tests are still copied and import-rewritten when their
		// package is reachable, but they cannot keep pruned runtime packages alive.
		if strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			p, _ := strconv.Unquote(spec.Path.Value)
			if strings.HasPrefix(p, kernelModule+"/") {
				imports[pkg] = append(imports[pkg], strings.TrimPrefix(p, kernelModule+"/"))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	reachable := map[string]bool{}
	queue := append([]string(nil), entries...)
	for len(queue) > 0 {
		pkg := queue[0]
		queue = queue[1:]
		if reachable[pkg] {
			continue
		}
		reachable[pkg] = true
		queue = append(queue, imports[pkg]...)
	}
	for pkg := range packages {
		if pkg == "." || reachable[pkg] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(pkg))); err != nil {
			return err
		}
	}
	return nil
}

func writeMetadata(root, source string, o options, rules []pruneRule) error {
	if err := copyFile(filepath.Join(source, "LICENSE"), filepath.Join(root, "LICENSE.mihomo"), 0o644); err != nil {
		return err
	}
	upstreamMod, err := os.ReadFile(filepath.Join(source, "go.mod"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "UPSTREAM.go.mod"), upstreamMod, 0o644); err != nil {
		return err
	}
	metadata := `# Fused Mihomo upstream

This tree is a deep source fusion, not an external Go module or subprocess.
The original GPL-3.0 license is preserved in LICENSE.mihomo.

## Baseline

- Tag: ` + "`" + o.tag + "`" + `
- Commit: ` + "`" + o.commit + "`" + `
- Imported: ` + time.Now().UTC().Format(time.RFC3339) + `
- Original module: ` + "`" + upstreamModule + "`" + `
- Fused module: ` + "`" + kernelModule + "`" + `
- Dependency snapshot: ` + "`" + `UPSTREAM.go.mod` + "`" + ` (read-only)

## Mechanical import

Run from the proxy repository root:

` + "```sh" + `
go run ./backend/tools/mihomo-import --tag ` + o.tag + ` --commit ` + o.commit + ` --dest backend/kernel
` + "```" + `

The command shallow-clones the tag, verifies the exact commit, applies prune.txt,
rewrites imports with go/ast (including build-tagged and test files), merges all
requirements and replacements, computes the local package dependency closure,
and builds the result. An offline archive can be supplied with --source; that
mode deliberately bypasses git verification and must only use a pinned archive.

## Pruned paths

` + sortedRuleLines(rules) + `

## Local changes

Local fixes are made on main, never hidden in importer overlays. Every changed
fused file must be registered here so the vendor merge exposes upstream/local
conflicts instead of silently replacing either side.

| File | Reason | Upstream candidate |
| --- | --- | --- |
| (none in mechanical vendor output) | Import, pruning and module path rewrite only | N/A |

## Vendor-branch upgrade workflow

1. Start from the clean vendor/mihomo branch and run the importer with the new
   tag and full expected commit. Commit only this mechanical output there.
2. Return to main and merge vendor/mihomo with the normal three-way git merge.
   Do not delete and recreate kernel on main.
3. Resolve every conflict deliberately. Keep proxy safety patches, update their
   entries in this table, and never silence a conflict by taking a whole side.
4. Run CGO_ENABLED=0 go build ./kernel/... and go test ./kernel/... from backend.
   Compare every replace in UPSTREAM.go.mod with backend/go.mod.
5. For an upgrade drill, use an adjacent tag on a disposable branch, repeat the
   merge, confirm each local-change file conflicts when upstream touched it,
   then run the same build and tests. Do not commit hand edits to vendor/mihomo.

The maintainer performing the upgrade runs the git commands; the importer never
creates branches, commits, merges, or pushes.
`
	return os.WriteFile(filepath.Join(root, "UPSTREAM.md"), []byte(metadata), 0o644)
}

func mergeGoMod(backend, upstreamPath string) error {
	upstream, err := readModule(upstreamPath)
	if err != nil {
		return err
	}
	backendPath := filepath.Join(backend, "go.mod")
	if _, err := os.Stat(backendPath); errors.Is(err, os.ErrNotExist) {
		data, err := os.ReadFile(upstreamPath)
		if err != nil {
			return err
		}
		if err := os.WriteFile(backendPath, data, 0o644); err != nil {
			return err
		}
	}
	if err := goModEdit(backend, "-module="+proxyModule); err != nil {
		return err
	}
	if err := goModEdit(backend, "-go=1.25.0"); err != nil {
		return err
	}
	current, err := readModule(backendPath)
	if err != nil {
		return err
	}
	versions := map[string]string{}
	for _, req := range current.Require {
		versions[req.Path] = req.Version
	}
	for _, req := range upstream.Require {
		if old, ok := versions[req.Path]; ok && compareVersions(old, req.Version) >= 0 {
			continue
		}
		fmt.Printf("require %s %s\n", req.Path, req.Version)
		if err := goModEdit(backend, "-require="+req.Path+"@"+req.Version); err != nil {
			return err
		}
	}
	for _, req := range []struct{ path, version string }{{"github.com/jackc/pgx/v5", "v5.11.0"}, {"gopkg.in/yaml.v3", "v3.0.1"}} {
		if old := versions[req.path]; old != "" && compareVersions(old, req.version) >= 0 {
			continue
		}
		if err := goModEdit(backend, "-require="+req.path+"@"+req.version); err != nil {
			return err
		}
	}
	for _, repl := range upstream.Replace {
		old := repl.Old.Path
		if repl.Old.Version != "" {
			old += "@" + repl.Old.Version
		}
		replacement := repl.New.Path
		if repl.New.Version != "" {
			replacement += "@" + repl.New.Version
		}
		fmt.Printf("replace %s => %s\n", old, replacement)
		if err := goModEdit(backend, "-replace="+old+"="+replacement); err != nil {
			return err
		}
	}
	return nil
}

func readModule(path string) (*moduleJSON, error) {
	cmd := exec.Command("go", "mod", "edit", "-json", filepath.Base(path))
	cmd.Dir = filepath.Dir(path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w: %s", path, err, out)
	}
	var mod moduleJSON
	if err := json.Unmarshal(out, &mod); err != nil {
		return nil, err
	}
	return &mod, nil
}

func goModEdit(backend, arg string) error {
	cmd := exec.Command("go", "mod", "edit", arg)
	cmd.Dir = backend
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go mod edit %s: %w: %s", arg, err, out)
	}
	return nil
}

func compareVersions(a, b string) int {
	if a == b {
		return 0
	}
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.SplitN(v, "-", 2)[0], "v")
		parts := strings.Split(v, ".")
		out := make([]int, 3)
		for i := 0; i < len(parts) && i < 3; i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	aa, bb := parse(a), parse(b)
	for i := range aa {
		if aa[i] < bb[i] {
			return -1
		}
		if aa[i] > bb[i] {
			return 1
		}
	}
	return strings.Compare(a, b)
}

func sortedRuleLines(rules []pruneRule) string {
	lines := make([]string, 0, len(rules))
	for _, rule := range rules {
		lines = append(lines, "- `"+rule.pattern+"` — "+rule.reason)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

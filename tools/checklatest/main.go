package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const (
	cooldown    = 7 * 24 * time.Hour
	startMarker = "<!-- versions:start -->"
	endMarker   = "<!-- versions:end -->"
)

type kind int

const (
	goToolchain kind = iota
	appModule
	toolModule
)

type release struct {
	version string
	time    time.Time
}

type row struct {
	kind    kind
	path    string
	current string
	latest  release
	pick    release
	major   *major
	pulled  bool
	err     error
}

type major struct {
	path     string
	latest   release
	eligible *release
	oldest   release
}

type goRelease struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

type statusError struct {
	url  string
	code int
}

func (e statusError) Error() string {
	return fmt.Sprintf("GET %s: %d %s", e.url, e.code, http.StatusText(e.code))
}

type checker struct {
	client *http.Client
	now    time.Time
}

func main() {
	root := flag.String("root", ".", "repository root")
	readme := flag.String("readme", "", "README file whose versions table to rewrite")
	flag.Parse()
	if err := run(*root, *readme); err != nil {
		fmt.Fprintln(os.Stderr, "check:latest:", err)
		os.Exit(1)
	}
}

func run(root, readme string) error {
	c := checker{client: &http.Client{Timeout: 20 * time.Second}, now: time.Now().UTC()}
	rows, err := readRows(root)
	if err != nil {
		return err
	}
	c.check(context.Background(), rows)

	table := render(c.now, rows)
	fmt.Print(table)

	var failed []string
	for _, r := range rows {
		if r.err != nil {
			failed = append(failed, r.label())
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not check %s", strings.Join(failed, ", "))
	}
	if readme == "" {
		return nil
	}
	if err := writeReadme(readme, table); err != nil {
		return err
	}
	fmt.Println("\nUpdated the versions table in", readme)
	return nil
}

func (r row) label() string {
	switch r.kind {
	case goToolchain:
		return "Go toolchain"
	case toolModule:
		return r.path + " (tools/go.mod)"
	default:
		return r.path
	}
}

func readRows(root string) ([]row, error) {
	appMod, err := readMod(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	toolsMod, err := readMod(filepath.Join(root, "tools", "go.mod"))
	if err != nil {
		return nil, err
	}

	toolchain := "go" + appMod.Go.Version
	if appMod.Toolchain != nil {
		toolchain = appMod.Toolchain.Name
	}
	rows := []row{{kind: goToolchain, current: toolchain}}
	for _, r := range appMod.Require {
		if !r.Indirect {
			rows = append(rows, row{kind: appModule, path: r.Mod.Path, current: r.Mod.Version})
		}
	}
	for _, r := range toolsMod.Require {
		if !r.Indirect || providesTool(toolsMod, r.Mod.Path) {
			rows = append(rows, row{kind: toolModule, path: r.Mod.Path, current: r.Mod.Version})
		}
	}
	return rows, nil
}

func readMod(path string) (*modfile.File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return modfile.Parse(path, data, nil)
}

func providesTool(f *modfile.File, modPath string) bool {
	for _, t := range f.Tool {
		owner := ""
		for _, r := range f.Require {
			p := r.Mod.Path
			if (t.Path == p || strings.HasPrefix(t.Path, p+"/")) && len(p) > len(owner) {
				owner = p
			}
		}
		if owner == modPath {
			return true
		}
	}
	return false
}

func (c checker) check(ctx context.Context, rows []row) {
	var wg sync.WaitGroup
	for i := range rows {
		wg.Go(func() {
			r := &rows[i]
			if r.kind == goToolchain {
				r.err = c.goToolchain(ctx, r)
				return
			}
			if r.err = c.module(ctx, r); r.err == nil {
				r.major, r.err = c.nextMajor(ctx, r.path)
			}
		})
	}
	wg.Wait()
}

func (c checker) versionsSince(ctx context.Context, path, floor string) ([]string, *modfile.File, error) {
	escaped, err := module.EscapePath(path)
	if err != nil {
		return nil, nil, err
	}
	body, err := c.get(ctx, "https://proxy.golang.org/"+escaped+"/@v/list")
	if err != nil {
		return nil, nil, err
	}
	var versions []string
	for v := range strings.FieldsSeq(string(body)) {
		if semver.IsValid(v) && semver.Prerelease(v) == "" && (floor == "" || semver.Compare(v, floor) >= 0) {
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		return nil, nil, nil
	}
	semver.Sort(versions)
	slices.Reverse(versions)

	modBody, err := c.get(ctx, "https://proxy.golang.org/"+escaped+"/@v/"+versions[0]+".mod")
	if err != nil {
		return nil, nil, err
	}
	mod, err := modfile.ParseLax(path+"@"+versions[0]+"/go.mod", modBody, nil)
	if err != nil {
		return nil, nil, err
	}
	return slices.DeleteFunc(versions, func(v string) bool { return retracted(mod, v) }), mod, nil
}

func retracted(mod *modfile.File, v string) bool {
	for _, r := range mod.Retract {
		if semver.Compare(v, r.Low) >= 0 && semver.Compare(v, r.High) <= 0 {
			return true
		}
	}
	return false
}

func (c checker) published(ctx context.Context, path, version string) (time.Time, error) {
	escaped, err := module.EscapePath(path)
	if err != nil {
		return time.Time{}, err
	}
	info, err := c.get(ctx, "https://proxy.golang.org/"+escaped+"/@v/"+version+".info")
	if err != nil {
		return time.Time{}, err
	}
	var parsed struct{ Time time.Time }
	if err := json.Unmarshal(info, &parsed); err != nil {
		return time.Time{}, err
	}
	return parsed.Time.UTC(), nil
}

func (c checker) module(ctx context.Context, r *row) error {
	versions, mod, err := c.versionsSince(ctx, r.path, r.current)
	if err != nil {
		return err
	}
	r.pulled = mod != nil && retracted(mod, r.current)
	if !slices.Contains(versions, r.current) {
		versions = append(versions, r.current)
	}
	r.pick = release{version: r.current}
	for i, v := range versions {
		t, err := c.published(ctx, r.path, v)
		if err != nil {
			return err
		}
		if i == 0 {
			r.latest = release{version: v, time: t}
		}
		if v == r.current || c.now.Sub(t) >= cooldown {
			r.pick = release{version: v, time: t}
			return nil
		}
	}
	return nil
}

var majorSuffix = regexp.MustCompile(`/v([0-9]+)$`)

func (c checker) nextMajor(ctx context.Context, path string) (*major, error) {
	next, prefix := 2, path
	if m := majorSuffix.FindStringSubmatch(path); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, err
		}
		next, prefix = n+1, strings.TrimSuffix(path, m[0])
	}
	candidate := fmt.Sprintf("%s/v%d", prefix, next)

	versions, _, err := c.versionsSince(ctx, candidate, "")
	var status statusError
	if errors.As(err, &status) && (status.code == http.StatusNotFound || status.code == http.StatusGone) {
		return nil, nil
	}
	if err != nil || len(versions) == 0 {
		return nil, err
	}

	m := &major{path: candidate}
	for i, v := range versions {
		t, err := c.published(ctx, candidate, v)
		if err != nil {
			return nil, err
		}
		rel := release{version: v, time: t}
		if i == 0 {
			m.latest = rel
		}
		m.oldest = rel
		if c.now.Sub(t) >= cooldown {
			m.eligible = &rel
			break
		}
	}
	return m, nil
}

func (c checker) goToolchain(ctx context.Context, r *row) error {
	body, err := c.get(ctx, "https://go.dev/dl/?mode=json")
	if err != nil {
		return err
	}
	var releases []goRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return err
	}
	var newer []string
	for _, rel := range releases {
		if rel.Stable && semver.Compare(goSemver(rel.Version), goSemver(r.current)) >= 0 {
			newer = append(newer, rel.Version)
		}
	}
	slices.SortFunc(newer, func(a, b string) int { return semver.Compare(goSemver(b), goSemver(a)) })
	if len(newer) == 0 {
		return errors.New("go.dev listed no stable release at or above " + r.current)
	}
	r.pick = release{version: r.current}
	for i, v := range newer {
		t, err := c.published(ctx, "golang.org/toolchain", fmt.Sprintf("v0.0.1-%s.%s-%s", v, runtime.GOOS, runtime.GOARCH))
		if err != nil {
			return err
		}
		rel := release{version: v, time: t}
		if i == 0 {
			r.latest = rel
		}
		if goMinor(v) == goMinor(r.current) || c.now.Sub(t) >= cooldown {
			r.pick = rel
			return nil
		}
	}
	return nil
}

func goSemver(v string) string {
	return "v" + strings.TrimPrefix(v, "go")
}

func goMinor(v string) string {
	return semver.MajorMinor(goSemver(v))
}

func (c checker) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, statusError{url: url, code: res.StatusCode}
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}

func render(now time.Time, rows []row) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Checked %s (UTC) against go.dev and proxy.golang.org. Releases younger than 7 days and retracted versions are never recommended. Go patch releases are the exception to the 7 days: they carry the standard library's security fixes.\n\n", now.Format(time.DateOnly))
	b.WriteString("| Package | In use | Latest | Published | Action |\n|---|---|---|---|---|\n")
	for _, r := range rows {
		if r.err != nil {
			fmt.Fprintf(&b, "| %s | %s | ? | ? | could not check: %v |\n", r.label(), r.current, r.err)
			continue
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", r.label(), r.current, r.latest.version, r.latest.time.Format(time.DateOnly), action(now, r))
	}
	return b.String()
}

func action(now time.Time, r row) string {
	var parts []string
	if r.pulled {
		parts = append(parts, "retracted by its maintainer")
	}
	switch {
	case r.pulled && r.latest.version == r.current:
		parts = append(parts, "nothing newer exists, downgrade to an earlier release")
	case r.latest.version == r.current:
		parts = append(parts, "up to date")
	case r.pick.version != r.current:
		parts = append(parts, "update to "+r.pick.version)
		if r.pick.version != r.latest.version {
			parts = append(parts, r.latest.version+" after "+r.latest.time.Add(cooldown).Format(time.DateOnly))
		}
	default:
		days := int(now.Sub(r.latest.time).Hours() / 24)
		parts = append(parts, fmt.Sprintf("wait: %s is %d days old, update after %s", r.latest.version, days, r.latest.time.Add(cooldown).Format(time.DateOnly)))
	}
	if m := r.major; m != nil {
		eligible := "none old enough yet, " + m.oldest.version + " eligible " + m.oldest.time.Add(cooldown).Format(time.DateOnly)
		if m.eligible != nil {
			eligible = m.eligible.version + " is old enough"
		}
		parts = append(parts, fmt.Sprintf("new major %s (latest %s; %s), read its migration guide first", m.path, m.latest.version, eligible))
	}
	return strings.Join(parts, "; ")
}

func writeReadme(path, table string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(data)
	start, end := strings.Index(s, startMarker), strings.Index(s, endMarker)
	if start < 0 || end < start {
		return fmt.Errorf("%s needs %s and %s around the versions table", path, startMarker, endMarker)
	}
	out := s[:start+len(startMarker)] + "\n" + table + s[end:]
	return os.WriteFile(path, []byte(out), 0o644)
}

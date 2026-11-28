package app_test

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var restoreCopyName = regexp.MustCompile(`^pre-restore-\d{8}T\d{6}Z-\d+\.sql\.gz$`)

func writeGzip(t *testing.T, path, content string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func restoreFixture(t *testing.T) (provisionResult, string) {
	t.Helper()
	partner := provisionPartner(t)
	backup := filepath.Join(backupsDir(partner), "backup-20260101T000000Z-1.sql.gz")
	writeGzip(t, backup, "-- the partner's data from an earlier day: CREATE TABLE bookings (id int);\n")
	return partner, filepath.ToSlash(backup)
}

func TestRestoreHelp(t *testing.T) {
	r := runProvision(t, scriptPath(t, "restore.sh"), nil, "--help")
	eq(t, r.code, 0, "exit code")
	contains(t, r.stderr, "usage: restore.sh", "help")
	eq(t, r.log, "", "docker was not called")
}

func TestRestoreRejectsBadInput(t *testing.T) {
	partner, backup := restoreFixture(t)
	notGzip := filepath.Join(t.TempDir(), "dump.sql.gz")
	if err := os.WriteFile(notGzip, []byte("this is plain text and not a gzip file at all, no matter how long it is"), 0o600); err != nil {
		t.Fatal(err)
	}
	tiny := filepath.Join(t.TempDir(), "tiny.sql.gz")
	writeGzip(t, tiny, "x")

	cases := map[string][]string{
		"no arguments":                  {},
		"only a slug":                   {"acme"},
		"three arguments":               {"acme", backup, "extra", "--yes"},
		"upper-case slug":               {"Acme", backup, "--yes"},
		"slug that tries a path":        {"../acme", backup, "--yes"},
		"unknown option":                {"acme", backup, "--force"},
		"a backup that does not exist":  {"acme", filepath.ToSlash(filepath.Join(t.TempDir(), "nope.sql.gz")), "--yes"},
		"a folder instead of a file":    {"acme", filepath.ToSlash(t.TempDir()), "--yes"},
		"a file that is not gzip":       {"acme", filepath.ToSlash(notGzip), "--yes"},
		"a dump that is almost empty":   {"acme", filepath.ToSlash(tiny), "--yes"},
		"a partner that does not exist": {"nobody", backup, "--yes"},
		"without --yes":                 {"acme", backup},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			r := runOn(t, scriptPath(t, "restore.sh"), partner, nil, args...)
			eq(t, r.code, 2, "exit code")
			if r.stderr == "" {
				t.Fatal("an error message is expected")
			}
			for _, action := range []string{" exec ", " stop ", " up ", " run "} {
				lacks(t, r.log, action, "nothing may be touched")
			}
		})
	}
	t.Run("the refusal without --yes explains itself", func(t *testing.T) {
		r := runOn(t, scriptPath(t, "restore.sh"), partner, nil, "acme", backup)
		contains(t, r.stderr, "run it again with --yes", "stderr")
		eq(t, len(listBackups(t, backupsDir(partner))), 1, "no safety copy is made without confirmation")
	})
}

func TestRestoreReplacesTheDatabase(t *testing.T) {
	partner, backup := restoreFixture(t)
	r := runOn(t, scriptPath(t, "restore.sh"), partner, nil, "acme", backup, "--yes")
	eq(t, r.code, 0, "exit code: "+r.stderr)

	lines := strings.Split(strings.TrimSpace(r.log), "\n")
	index := func(fragment string) int {
		for position, line := range lines {
			if strings.Contains(line, fragment) {
				return position
			}
		}
		return -1
	}
	dump, stop, drop, load := index("pg_dump"), index(" stop api"), index("DROP DATABASE rentcar WITH (FORCE)"), index("-d rentcar -v ON_ERROR_STOP=1 -q")
	migrate, up := index(" run --rm -T migrate"), index(" up -d")
	for name, position := range map[string]int{"safety dump": dump, "stop": stop, "drop": drop, "load": load, "migrate": migrate, "up": up} {
		if position < 0 {
			t.Fatalf("missing the %s step in %v", name, lines)
		}
	}
	if !(dump < stop && stop < drop && drop < load && load < migrate && migrate < up) {
		t.Fatalf("the steps are out of order: dump %d, stop %d, drop %d, load %d, migrate %d, up %d", dump, stop, drop, load, migrate, up)
	}
	contains(t, r.log, "CREATE DATABASE rentcar", "the database is recreated")
	contains(t, r.stdin, "CREATE TABLE bookings", "the backup is what is loaded")
	contains(t, r.log, "curl -fsS -o /dev/null http://127.0.0.1:8080/healthz", "the health check")

	var copies []string
	for _, name := range listBackups(t, backupsDir(partner)) {
		if restoreCopyName.MatchString(name) {
			copies = append(copies, name)
		}
	}
	eq(t, len(copies), 1, "one safety copy")
	contains(t, gunzip(t, filepath.Join(backupsDir(partner), copies[0])), "CREATE TABLE users", "the safety copy holds the database as it was")
	if !regexp.MustCompile(`(?m)^The previous database is kept as the safety copy: .+` + regexp.QuoteMeta(copies[0]) + `$`).MatchString(r.stdout) {
		t.Fatalf("the closing summary must name the safety copy:\n%s", r.stdout)
	}
	contains(t, r.stdout, `Partner "acme" is restored`, "summary")
	contains(t, gunzip(t, strings.TrimPrefix(backup, "")), "CREATE TABLE bookings", "the backup file itself is untouched")
}

func TestRestoreFailures(t *testing.T) {
	cases := []struct {
		name         string
		env          []string
		code         int
		message      string
		notAfterward []string
	}{
		{"the safety copy fails", []string{"FAKE_FAIL_ON=pg_dump"}, 1, "the safety copy failed; nothing was changed", []string{" stop ", "psql", " up "}},
		{"the database cannot be loaded", []string{"FAKE_FAIL_ON=-d rentcar -v"}, 1, "the database may be incomplete and the API stays stopped", []string{" up ", " migrate"}},
		{"the migrations fail", []string{"FAKE_FAIL_ON= migrate"}, 1, "", []string{" up "}},
		{"the API does not become healthy", []string{"FAKE_CURL_FAILS=1"}, 1, "did not become healthy", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			partner, backup := restoreFixture(t)
			r := runOn(t, scriptPath(t, "restore.sh"), partner, tc.env, "acme", backup, "--yes")
			eq(t, r.code, tc.code, "exit code")
			if tc.message != "" {
				contains(t, r.stderr, tc.message, "stderr")
			}
			lacks(t, r.stdout, "is restored", "no success summary")
			for _, fragment := range tc.notAfterward {
				lacks(t, r.log, fragment, "later steps are not attempted")
			}
			eq(t, gunzip(t, strings.TrimPrefix(backup, "")), "-- the partner's data from an earlier day: CREATE TABLE bookings (id int);\n", "the backup is never modified")
		})
	}
	t.Run("a failed load names the safety copy", func(t *testing.T) {
		partner, backup := restoreFixture(t)
		r := runOn(t, scriptPath(t, "restore.sh"), partner, []string{"FAKE_FAIL_ON=-d rentcar -v"}, "acme", backup, "--yes")
		if !regexp.MustCompile(`restore the safety copy \(.+pre-restore-\d{8}T\d{6}Z-\d+\.sql\.gz\)`).MatchString(r.stderr) {
			t.Fatalf("the message must name the safety copy:\n%s", r.stderr)
		}
	})
}

package app_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

var backupName = regexp.MustCompile(`^backup-\d{8}T\d{6}Z-\d+\.sql\.gz$`)

func scriptPath(t *testing.T, name string) string {
	t.Helper()
	provisionScript(t)
	script, err := filepath.Abs("../../../scripts/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func runOn(t *testing.T, script string, partner provisionResult, env []string, args ...string) provisionResult {
	t.Helper()
	env = append([]string{"PROVISION_ROOT=" + filepath.ToSlash(partner.root)}, env...)
	result := runProvision(t, script, env, args...)
	result.root = partner.root
	return result
}

func backupsDir(partner provisionResult) string {
	return filepath.Join(partner.root, "acme", "backups")
}

func seedBackups(t *testing.T, partner provisionResult, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(backupsDir(partner), name), []byte("seed"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func listBackups(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func seeds(prefix string, count int) []string {
	var names []string
	for i := 1; i <= count; i++ {
		names = append(names, prefix+"-2026010"+string(rune('0'+i))+"T000000Z-1.sql.gz")
	}
	return names
}

func TestBackupHelp(t *testing.T) {
	r := runProvision(t, scriptPath(t, "backup.sh"), nil, "--help")
	eq(t, r.code, 0, "exit code")
	contains(t, r.stderr, "usage: backup.sh", "help")
	eq(t, r.log, "", "docker was not called")
}

func TestBackupRejectsBadArguments(t *testing.T) {
	partner := provisionPartner(t)
	cases := map[string][]string{
		"no arguments":                  {},
		"two slugs":                     {"acme", "beta"},
		"upper-case slug":               {"Acme"},
		"slug that tries a path":        {"../acme"},
		"unknown option":                {"acme", "--force"},
		"--keep without a value":        {"acme", "--keep"},
		"--keep zero":                   {"acme", "--keep", "0"},
		"--keep negative":               {"acme", "--keep", "-1"},
		"--keep text":                   {"acme", "--keep", "many"},
		"--keep a fraction":             {"acme", "--keep", "1.5"},
		"--keep above the limit":        {"acme", "--keep", "3651"},
		"--label that is not allowed":   {"acme", "--label", "pre-upgrade"},
		"--label with a path":           {"acme", "--label", "../x"},
		"--dest with an empty value":    {"acme", "--dest", ""},
		"a partner that does not exist": {"nobody"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, args...)
			eq(t, r.code, 2, "exit code")
			if r.stderr == "" {
				t.Fatal("an error message is expected")
			}
			lacks(t, r.log, " exec ", "no dump is attempted")
		})
	}
	t.Run("a folder that provision.sh did not create", func(t *testing.T) {
		if err := os.Remove(filepath.Join(partner.root, "acme", "partner.conf")); err != nil {
			t.Fatal(err)
		}
		r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme")
		eq(t, r.code, 2, "exit code")
		contains(t, r.stderr, "was not provisioned", "error")
	})
}

func TestBackupMakesADump(t *testing.T) {
	partner := provisionPartner(t)
	r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme")
	eq(t, r.code, 0, "exit code: "+r.stderr)

	var made []string
	for _, name := range listBackups(t, backupsDir(partner)) {
		if backupName.MatchString(name) {
			made = append(made, name)
		}
	}
	eq(t, len(made), 1, "one backup")
	path := filepath.Join(backupsDir(partner), made[0])
	contains(t, gunzip(t, path), "CREATE TABLE users", "the dump")
	contains(t, r.stdout, "backup: ", "the summary")
	contains(t, r.stdout, made[0], "the summary names the file")
	contains(t, r.log, " exec -T db pg_dump -U rentcar -d rentcar --no-owner", "the dump command")
	for _, action := range []string{" up ", " stop ", " run ", " down "} {
		lacks(t, r.log, action, "a backup never touches the running stack")
	}
	for _, name := range listBackups(t, backupsDir(partner)) {
		if strings.HasPrefix(name, ".") {
			t.Fatalf("no partial file or lock may remain: %s", name)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, info.Mode().Perm(), os.FileMode(0o600), "backup mode")
	}
	t.Run("a second backup is a separate file", func(t *testing.T) {
		again := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme")
		eq(t, again.code, 0, "exit code")
		count := 0
		for _, name := range listBackups(t, backupsDir(partner)) {
			if backupName.MatchString(name) {
				count++
			}
		}
		eq(t, count, 2, "backups")
	})
}

func TestBackupRetention(t *testing.T) {
	partner := provisionPartner(t)
	seedBackups(t, partner, seeds("backup", 6)...)
	seedBackups(t, partner, seeds("pre-upgrade", 7)...)
	seedBackups(t, partner, seeds("pre-restore", 7)...)
	unrelated := []string{"notes.txt", "backup-latest.sql.gz", "other-20260101T000000Z-1.sql.gz", "backup-20260101T000000Z-1.sql.gz.bak", "pre-upgrade-notes.sql.gz"}
	seedBackups(t, partner, unrelated...)

	r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme", "--keep", "3")
	eq(t, r.code, 0, "exit code: "+r.stderr)

	present := map[string]bool{}
	for _, name := range listBackups(t, backupsDir(partner)) {
		present[name] = true
	}
	kept := 0
	for name := range present {
		if backupName.MatchString(name) {
			kept++
		}
	}
	eq(t, kept, 3, "the newest three scheduled backups are kept")
	for _, name := range seeds("backup", 6)[4:] {
		if !present[name] {
			t.Fatalf("the newest seeded backup %s must be kept", name)
		}
	}
	for _, name := range seeds("backup", 6)[:4] {
		if present[name] {
			t.Fatalf("the older backup %s must be deleted", name)
		}
	}
	for _, family := range []string{"pre-upgrade", "pre-restore"} {
		names := seeds(family, 7)
		for _, name := range names[:2] {
			if present[name] {
				t.Fatalf("%s must be trimmed to the newest five", name)
			}
		}
		for _, name := range names[2:] {
			if !present[name] {
				t.Fatalf("%s must be kept", name)
			}
		}
	}
	for _, name := range unrelated {
		if !present[name] {
			t.Fatalf("a file that is not a backup must never be deleted: %s", name)
		}
	}

	t.Run("--keep 1 keeps only the new backup", func(t *testing.T) {
		again := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme", "--keep", "1")
		eq(t, again.code, 0, "exit code")
		count := 0
		for _, name := range listBackups(t, backupsDir(partner)) {
			if strings.HasPrefix(name, "backup-2026") || backupName.MatchString(name) {
				count++
			}
		}
		eq(t, count, 1+1, "the newest backup plus the unrelated-looking backup-latest file")
	})
}

func TestBackupDeletesNothingWhenTheDumpFails(t *testing.T) {
	cases := map[string][]string{"the dump command fails": {"FAKE_FAIL_ON=pg_dump"}, "the dump is empty": {"FAKE_EMPTY_DUMP=1"}}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			partner := provisionPartner(t)
			seedBackups(t, partner, seeds("backup", 4)...)
			seedBackups(t, partner, seeds("pre-upgrade", 7)...)
			before := listBackups(t, backupsDir(partner))

			r := runOn(t, scriptPath(t, "backup.sh"), partner, env, "acme", "--keep", "1")
			eq(t, r.code, 1, "exit code")
			contains(t, r.stderr, "no backup was kept and nothing was deleted", "stderr")
			eq(t, strings.Join(listBackups(t, backupsDir(partner)), ","), strings.Join(before, ","), "the folder is exactly as before")
		})
	}
}

func TestBackupWithTheRestoreLabel(t *testing.T) {
	partner := provisionPartner(t)
	seedBackups(t, partner, seeds("pre-restore", 4)...)
	seedBackups(t, partner, seeds("backup", 4)...)
	seedBackups(t, partner, seeds("pre-upgrade", 7)...)

	r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme", "--label", "pre-restore", "--keep", "2")
	eq(t, r.code, 0, "exit code: "+r.stderr)
	names := listBackups(t, backupsDir(partner))
	restoreCopies, scheduled, upgradeCopies := 0, 0, 0
	for _, name := range names {
		switch {
		case strings.HasPrefix(name, "pre-upgrade-"):
			upgradeCopies++
		case strings.HasPrefix(name, "pre-restore-"):
			restoreCopies++
		case strings.HasPrefix(name, "backup-"):
			scheduled++
		}
	}
	eq(t, restoreCopies, 2, "pre-restore copies are trimmed to --keep")
	eq(t, scheduled, 4, "scheduled backups are not touched by a safety copy")
	eq(t, upgradeCopies, 7, "upgrade copies are not touched by a safety copy")
}

func TestBackupLock(t *testing.T) {
	partner := provisionPartner(t)
	lock := filepath.Join(backupsDir(partner), ".lock")

	t.Run("a running backup blocks another", func(t *testing.T) {
		if err := os.Mkdir(lock, 0o700); err != nil {
			t.Fatal(err)
		}
		r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme")
		eq(t, r.code, 1, "exit code")
		contains(t, r.stderr, "another backup of acme seems to be running", "stderr")
		lacks(t, r.log, " exec ", "no dump is attempted")
		if _, err := os.Stat(lock); err != nil {
			t.Fatal("a lock that this run did not take must not be removed")
		}
	})
	t.Run("a stale lock is taken over", func(t *testing.T) {
		old := time.Now().Add(-4 * time.Hour)
		if err := os.Chtimes(lock, old, old); err != nil {
			t.Fatal(err)
		}
		r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme")
		eq(t, r.code, 0, "exit code: "+r.stderr)
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("the lock is released at the end")
		}
	})
	t.Run("the lock is released after a failure too", func(t *testing.T) {
		r := runOn(t, scriptPath(t, "backup.sh"), partner, []string{"FAKE_FAIL_ON=pg_dump"}, "acme")
		eq(t, r.code, 1, "exit code")
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("the lock is released after a failed dump")
		}
	})
}

func TestBackupCopiesToAnotherFolder(t *testing.T) {
	partner := provisionPartner(t)
	dest := filepath.Join(t.TempDir(), "offsite", "acme")
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range seeds("backup", 4) {
		if err := os.WriteFile(filepath.Join(dest, name), []byte("seed"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	r := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme", "--dest", filepath.ToSlash(dest), "--keep", "2")
	eq(t, r.code, 0, "exit code: "+r.stderr)
	contains(t, r.stdout, "copied to", "summary")

	var copied string
	for _, name := range listBackups(t, dest) {
		if backupName.MatchString(name) {
			copied = name
		}
	}
	if copied == "" {
		t.Fatalf("the new backup must be copied: %v", listBackups(t, dest))
	}
	contains(t, gunzip(t, filepath.Join(dest, copied)), "CREATE TABLE users", "the copy")
	eq(t, len(listBackups(t, dest)), 2, "the copy folder keeps only --keep backups")

	t.Run("a destination that cannot be used is reported", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := runOn(t, scriptPath(t, "backup.sh"), partner, nil, "acme", "--dest", filepath.ToSlash(filepath.Join(blocker, "inside")))
		eq(t, bad.code, 1, "exit code")
		contains(t, bad.stderr, "the backup was made, but copying it", "stderr")
	})
}

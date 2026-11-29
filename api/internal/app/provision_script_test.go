package app_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const fakeDocker = `#!/usr/bin/env bash
echo "$*" >> "$FAKE_LOG"
if [[ "${1:-}" == compose && "${2:-}" == version ]]; then
	[[ -z "${FAKE_NO_COMPOSE:-}" ]] && exit 0
	exit 1
fi
case "$*" in
*" run "*) echo "STAFF_PASSWORD=${STAFF_PASSWORD:-<unset>} :: $*" >> "$FAKE_LOG.run" ;;
esac
[[ -n "${FAKE_FAIL_ON:-}" && "$*" == *"$FAKE_FAIL_ON"* ]] && exit 1
case "$*" in
*pg_dump*) [[ -n "${FAKE_EMPTY_DUMP:-}" ]] || echo "-- a fake database dump, long enough to look like one: CREATE TABLE users (id int);" ;;
*" psql "*) cat >> "$FAKE_LOG.stdin" ;;
esac
exit 0
`

const fakeCurl = `#!/usr/bin/env bash
echo "curl $*" >> "$FAKE_LOG"
[[ -z "${FAKE_CURL_FAILS:-}" ]] || exit 22
if [[ -n "${FAKE_BAD_IMAGE:-}" ]] && grep -q "$FAKE_BAD_IMAGE" "$PROVISION_ROOT"/*/docker-compose.yml; then exit 22; fi
case "$*" in
*/dev/null*) ;;
*) echo "{\"status\":\"ok\",\"version\":\"${FAKE_VERSION:-dev}\"}" ;;
esac
`

type provisionResult struct {
	stdout, stderr string
	code           int
	log            string
	runLog         string
	stdin          string
	root           string
}

func provisionScript(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not on PATH")
	}
	if err := exec.Command("bash", "-c", "exit 0").Run(); err != nil {
		t.Skip("bash on PATH cannot run scripts (for example the Windows WSL launcher without a distribution)")
	}
	script, err := filepath.Abs("../../../scripts/provision.sh")
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func runProvision(t *testing.T, script string, env []string, args ...string) provisionResult {
	t.Helper()
	root := t.TempDir()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(fakeCurl), 0o755); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(t.TempDir(), "calls.log")

	command := exec.Command("bash", append([]string{"-c", `PATH="$(cygpath -u "$FAKE_BIN" 2>/dev/null || echo "$FAKE_BIN"):$PATH" exec bash "$@"`, "bash", filepath.ToSlash(script)}, args...)...)
	command.Env = append(os.Environ(),
		"FAKE_BIN="+filepath.ToSlash(bin),
		"PATH="+filepath.ToSlash(bin)+string(os.PathListSeparator)+os.Getenv("PATH"),
		"PROVISION_ROOT="+filepath.ToSlash(root),
		"PROVISION_POLL_SECONDS=0",
		"PROVISION_POLL_TRIES=3",
		"FAKE_LOG="+filepath.ToSlash(logFile),
	)
	command.Env = append(command.Env, env...)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	code := 0
	if err := command.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatal(err)
		}
		code = exitErr.ExitCode()
	}
	read := func(path string) string {
		content, _ := os.ReadFile(path)
		return strings.ReplaceAll(string(content), "\r", "")
	}
	return provisionResult{
		stdout: strings.ReplaceAll(stdout.String(), "\r", ""), stderr: stderr.String(), code: code,
		log: read(logFile), runLog: read(logFile + ".run"), stdin: read(logFile + ".stdin"), root: root,
	}
}

func (r provisionResult) file(t *testing.T, slug, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(r.root, slug, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(content), "\r", "")
}

func (r provisionResult) exists(slug, name string) bool {
	_, err := os.Stat(filepath.Join(r.root, slug, name))
	return err == nil
}

func (r provisionResult) printed(label string) string {
	match := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(label) + `:\s+(\S+)$`).FindStringSubmatch(r.stdout)
	if match == nil {
		return ""
	}
	return match[1]
}

func contains(t *testing.T, text, want, what string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Fatalf("%s must contain %q, got:\n%s", what, want, text)
	}
}

func lacks(t *testing.T, text, unwanted, what string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Fatalf("%s must not contain %q, got:\n%s", what, unwanted, text)
	}
}

func TestProvisionHelp(t *testing.T) {
	script := provisionScript(t)
	r := runProvision(t, script, nil, "--help")
	eq(t, r.code, 0, "exit code")
	contains(t, r.stderr, "usage: provision.sh", "help")
	eq(t, r.log, "", "docker was not called")
}

func TestProvisionRejectsBadArguments(t *testing.T) {
	script := provisionScript(t)
	good := []string{"acme", "--superadmin-email", "owner@acme.test"}
	with := func(extra ...string) []string { return append(append([]string{}, good...), extra...) }
	file := func(content string) string {
		path := filepath.Join(t.TempDir(), "partner.env")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(path)
	}

	cases := map[string][]string{
		"no arguments":                     {},
		"no slug":                          {"--superadmin-email", "owner@acme.test"},
		"two slugs":                        {"acme", "beta", "--superadmin-email", "owner@acme.test"},
		"upper-case slug":                  {"Acme", "--superadmin-email", "owner@acme.test"},
		"slug with a space":                {"ac me", "--superadmin-email", "owner@acme.test"},
		"slug with an underscore":          {"ac_me", "--superadmin-email", "owner@acme.test"},
		"slug ending with a dash":          {"acme-", "--superadmin-email", "owner@acme.test"},
		"slug of 31 characters":            {strings.Repeat("a", 31), "--superadmin-email", "owner@acme.test"},
		"slug that tries a path":           {"../acme", "--superadmin-email", "owner@acme.test"},
		"no superadmin email":              {"acme"},
		"superadmin email without domain":  {"acme", "--superadmin-email", "owner"},
		"superadmin email with a space":    {"acme", "--superadmin-email", "a b@acme.test"},
		"admin email that is not an email": with("--admin-email", "admin"),
		"unknown option":                   with("--force"),
		"option without a value":           {"acme", "--superadmin-email"},
		"option with an empty value":       with("--domain", ""),
		"port zero":                        with("--port", "0"),
		"port above 65535":                 with("--port", "65536"),
		"port that is not a number":        with("--port", "http"),
		"upper-case domain":                with("--domain", "API.Acme.test"),
		"domain with a space":              with("--domain", "api acme.test"),
		"missing settings file":            with("--settings", "/does/not/exist.json"),
		"missing env file":                 with("--env-file", "/does/not/exist.env"),
		"env file with a protected key":    with("--env-file", file("JWT_SECRET=mine\n")),
		"env file overriding the database": with("--env-file", file("DATABASE_URL=postgres://x\n")),
		"env file line without a value":    with("--env-file", file("SMTP_HOST\n")),
		"env value with a single quote":    with("--env-file", file("SMTP_PASSWORD=it's\n")),
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			r := runProvision(t, script, nil, args...)
			eq(t, r.code, 2, "exit code")
			if r.stderr == "" {
				t.Fatal("an error message is expected")
			}
			if strings.Contains(r.log, " up ") {
				t.Fatalf("nothing may be started: %s", r.log)
			}
			entries, _ := os.ReadDir(r.root)
			eq(t, len(entries), 0, "no folder was created")
		})
	}

	t.Run("without the compose plugin", func(t *testing.T) {
		r := runProvision(t, script, []string{"FAKE_NO_COMPOSE=1"}, good...)
		eq(t, r.code, 2, "exit code")
		contains(t, r.stderr, "compose plugin", "error")
	})
}

func TestProvisionMinimal(t *testing.T) {
	script := provisionScript(t)
	r := runProvision(t, script, nil, "acme", "--superadmin-email", "owner@acme.test")
	eq(t, r.code, 0, "exit code")

	env, dbEnv, compose := r.file(t, "acme", ".env"), r.file(t, "acme", "db.env"), r.file(t, "acme", "docker-compose.yml")
	jwt := regexp.MustCompile(`JWT_SECRET='([0-9a-f]+)'`).FindStringSubmatch(env)
	if jwt == nil || len(jwt[1]) != 64 {
		t.Fatalf("JWT_SECRET must be 64 hex characters:\n%s", env)
	}
	dbPassword := regexp.MustCompile(`POSTGRES_PASSWORD=([0-9a-f]+)`).FindStringSubmatch(dbEnv)
	if dbPassword == nil || len(dbPassword[1]) != 32 {
		t.Fatalf("POSTGRES_PASSWORD must be 32 hex characters:\n%s", dbEnv)
	}
	contains(t, env, "DATABASE_URL='postgres://rentcar:"+dbPassword[1]+"@db:5432/rentcar?sslmode=disable'", ".env")
	contains(t, env, "GIN_MODE='release'", ".env")
	lacks(t, env, "TRUSTED_PROXIES", ".env without a domain")

	eq(t, r.file(t, "acme", "partner.conf"), "slug=acme\nport=8080\nimage=build\n", "partner.conf")
	contains(t, compose, "image: postgres:16-alpine", "the database image stays unquoted")
	contains(t, compose, "name: rentcar-acme", "compose")
	contains(t, compose, `- "8080:8080"`, "compose")
	contains(t, compose, "condition: service_completed_successfully", "compose")
	contains(t, compose, "condition: service_healthy", "compose")
	lacks(t, compose, "caddy", "compose without a domain")
	if !regexp.MustCompile(`build: ".+/api"`).MatchString(compose) {
		t.Fatalf("the service must build from this checkout:\n%s", compose)
	}
	if r.exists("acme", "Caddyfile") || r.exists("acme", "settings.json") {
		t.Fatal("no Caddyfile or settings file without the options")
	}

	lines := strings.Split(strings.TrimSpace(r.log), "\n")
	if !strings.HasPrefix(lines[0], "compose version") {
		t.Fatalf("the prerequisites come first: %v", lines)
	}
	upIndex, runIndex := -1, -1
	for index, line := range lines {
		switch {
		case strings.Contains(line, " up -d"):
			upIndex = index
		case strings.Contains(line, " run ") && strings.Contains(line, "bootstrap"):
			runIndex = index
		}
	}
	if upIndex < 0 || runIndex < upIndex {
		t.Fatalf("the stack must start before the bootstrap runs: %v", lines)
	}
	contains(t, r.log, "curl -fsS -o /dev/null http://127.0.0.1:8080/healthz", "the health check")
	contains(t, r.runLog, "bootstrap -superadmin-email owner@acme.test -superadmin-name Superadmin", "bootstrap call")
	lacks(t, r.log, "createuser", "no admin was requested")
	lacks(t, r.log, "-settings", "no settings were requested")

	password := r.printed("Superadmin password")
	if len(password) != 24 {
		t.Fatalf("the superadmin password must be printed (24 hex characters), got %q in\n%s", password, r.stdout)
	}
	contains(t, r.runLog, "STAFF_PASSWORD="+password+" ::", "the password given to bootstrap is the printed one")
	lacks(t, r.log, password, "the docker arguments")
	lacks(t, r.stdout+r.stderr, jwt[1], "the output")
	lacks(t, r.stdout+r.stderr, dbPassword[1], "the output")
	eq(t, strings.Count(r.stdout, password), 1, "the password is printed once")
	for _, name := range []string{".env", "db.env", "docker-compose.yml"} {
		lacks(t, r.file(t, "acme", name), password, name)
	}
	contains(t, r.stdout, "API:                  http://localhost:8080", "summary")

	if runtime.GOOS != "windows" {
		for _, name := range []string{".env", "db.env"} {
			info, err := os.Stat(filepath.Join(r.root, "acme", name))
			if err != nil {
				t.Fatal(err)
			}
			eq(t, info.Mode().Perm(), os.FileMode(0o600), name+" mode")
		}
		info, err := os.Stat(filepath.Join(r.root, "acme"))
		if err != nil {
			t.Fatal(err)
		}
		eq(t, info.Mode().Perm(), os.FileMode(0o700), "folder mode")
	}

	t.Run("every provisioning gets its own secrets", func(t *testing.T) {
		other := runProvision(t, script, nil, "acme", "--superadmin-email", "owner@acme.test")
		eq(t, other.code, 0, "exit code")
		otherJWT := regexp.MustCompile(`JWT_SECRET='([0-9a-f]+)'`).FindStringSubmatch(other.file(t, "acme", ".env"))
		if otherJWT == nil || otherJWT[1] == jwt[1] {
			t.Fatal("the JWT secret must be random per partner")
		}
		if other.printed("Superadmin password") == password {
			t.Fatal("the superadmin password must be random per partner")
		}
	})
}

func TestProvisionWithEveryOption(t *testing.T) {
	script := provisionScript(t)
	dir := t.TempDir()
	settings := filepath.Join(dir, "partner.json")
	profile, err := os.ReadFile(filepath.Join("testdata", "profiles", "strict.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, profile, 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(dir, "partner.env")
	secrets := "# the partner's own keys\r\n\r\nMIDTRANS_SERVER_KEY=SB-Mid-server-abc\r\nSMTP_HOST=\"smtp.acme.test\"\nSMTP_PASSWORD='p@ss $word #1'\nAPP_URL=https://acme.test\n"
	if err := os.WriteFile(envFile, []byte(secrets), 0o600); err != nil {
		t.Fatal(err)
	}

	r := runProvision(t, script, nil, "acme-co", "--superadmin-email", "owner@acme.test", "--superadmin-name", "Acme Owner",
		"--admin-email", "admin@acme.test", "--admin-name", "Acme Admin", "--settings", filepath.ToSlash(settings),
		"--env-file", filepath.ToSlash(envFile), "--domain", "api.acme.test", "--port", "9090", "--image", "ghcr.io/acme/rentcar:1.2.0")
	eq(t, r.code, 0, "exit code: "+r.stderr)

	env, compose := r.file(t, "acme-co", ".env"), r.file(t, "acme-co", "docker-compose.yml")
	contains(t, env, "MIDTRANS_SERVER_KEY='SB-Mid-server-abc'", ".env")
	contains(t, env, "SMTP_HOST='smtp.acme.test'", ".env (double quotes are removed)")
	contains(t, env, "SMTP_PASSWORD='p@ss $word #1'", ".env (a password is kept literally)")
	contains(t, env, "APP_URL='https://acme.test'", ".env")
	contains(t, env, "TRUSTED_PROXIES='172.30.77.0/24'", ".env behind Caddy")
	lacks(t, env, "the partner's own keys", ".env (comments are not copied)")
	lacks(t, env, "\r", ".env line endings")

	eq(t, r.file(t, "acme-co", "partner.conf"), "slug=acme-co\nport=9090\nimage=ghcr.io/acme/rentcar:1.2.0\n", "partner.conf")
	contains(t, compose, "name: rentcar-acme-co", "compose")
	contains(t, compose, `image: "ghcr.io/acme/rentcar:1.2.0"`, "compose")
	lacks(t, compose, "build:", "compose with a published image")
	contains(t, compose, `- "127.0.0.1:9090:8080"`, "the API is only reachable through Caddy")
	contains(t, compose, "image: caddy:2-alpine", "compose")
	contains(t, compose, "subnet: 172.30.77.0/24", "compose")
	eq(t, r.file(t, "acme-co", "Caddyfile"), "api.acme.test {\n\treverse_proxy api:8080\n}\n", "Caddyfile")
	eq(t, r.file(t, "acme-co", "settings.json"), strings.ReplaceAll(string(profile), "\r", ""), "settings copy")

	contains(t, r.log, "curl -fsS -o /dev/null http://127.0.0.1:9090/healthz", "the health check uses the chosen port")
	contains(t, r.runLog, "-v "+filepath.ToSlash(filepath.Join(r.root, "acme-co", "settings.json"))+":/provision/settings.json:ro", "settings mount")
	contains(t, r.runLog, "bootstrap -superadmin-email owner@acme.test -superadmin-name Acme Owner -settings /provision/settings.json", "bootstrap call")
	contains(t, r.runLog, "createuser -email admin@acme.test -name Acme Admin -role admin", "admin call")

	superadmin, admin := r.printed("Superadmin password"), r.printed("Admin password")
	if superadmin == "" || admin == "" || superadmin == admin {
		t.Fatalf("two different passwords must be printed:\n%s", r.stdout)
	}
	contains(t, r.runLog, "STAFF_PASSWORD="+superadmin+" :: ", "the superadmin password")
	contains(t, r.runLog, "STAFF_PASSWORD="+admin+" :: ", "the admin password")
	lacks(t, r.log, superadmin, "docker arguments")
	lacks(t, r.log, admin, "docker arguments")
	contains(t, r.stdout, "API:                  https://api.acme.test", "summary")
	contains(t, r.stdout, "Admin email:          admin@acme.test", "summary")
	lacks(t, r.stdout+r.stderr, "p@ss $word #1", "the output")
}

func TestProvisionRefusesAnExistingFolder(t *testing.T) {
	script := provisionScript(t)
	first := runProvision(t, script, nil, "acme", "--superadmin-email", "owner@acme.test")
	eq(t, first.code, 0, "first run")
	before := first.file(t, "acme", ".env")

	second := runProvision(t, script, []string{"PROVISION_ROOT=" + filepath.ToSlash(first.root)}, "acme", "--superadmin-email", "owner@acme.test")
	eq(t, second.code, 2, "second run")
	contains(t, second.stderr, "already exists", "error")
	lacks(t, second.log, " up ", "nothing is started again")
	eq(t, first.file(t, "acme", ".env"), before, "the existing secrets are untouched")
}

func TestProvisionFailures(t *testing.T) {
	script := provisionScript(t)
	args := []string{"acme", "--superadmin-email", "owner@acme.test", "--admin-email", "admin@acme.test"}

	cases := []struct {
		name    string
		env     []string
		message string
		notRun  string
	}{
		{"the stack does not start", []string{"FAKE_FAIL_ON= up -d"}, "to undo it run", "bootstrap"},
		{"the API never becomes healthy", []string{"FAKE_CURL_FAILS=1"}, "did not become healthy", "bootstrap"},
		{"the bootstrap fails", []string{"FAKE_FAIL_ON=bootstrap"}, "to undo it run", "createuser"},
		{"the admin cannot be created", []string{"FAKE_FAIL_ON=createuser"}, "to undo it run", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runProvision(t, script, tc.env, args...)
			eq(t, r.code, 1, "exit code")
			contains(t, r.stderr, tc.message, "stderr")
			lacks(t, r.stdout, "password", "no credentials are shown for a failed provisioning")
			lacks(t, r.stdout, "is ready", "no success summary")
			if tc.notRun != "" {
				lacks(t, r.log, tc.notRun, "later steps are not attempted")
			}
			if !r.exists("acme", ".env") {
				t.Fatal("the folder stays so that the failure can be inspected or undone")
			}
		})
	}
}

func TestProvisionInstallsABackupSchedule(t *testing.T) {
	script := provisionScript(t)
	args := []string{"acme", "--superadmin-email", "owner@acme.test"}

	t.Run("the default time", func(t *testing.T) {
		cronDir := t.TempDir()
		r := runProvision(t, script, []string{"CRON_DIR=" + filepath.ToSlash(cronDir)}, append(args, "--install-cron")...)
		eq(t, r.code, 0, "exit code: "+r.stderr)
		content, err := os.ReadFile(filepath.Join(cronDir, "rentcar-backup-acme"))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(content), "\r", "")
		contains(t, text, "# Daily database backup of the rentcar partner acme\n", "the cron file")
		contains(t, text, "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n", "a PATH cron can use")
		contains(t, text, "PROVISION_ROOT=", "the folder of the partners")
		if !regexp.MustCompile(`(?m)^30 2 \* \* \* root bash ".+/scripts/backup\.sh" "acme" >> ".+/acme/backups/backup\.log" 2>&1$`).MatchString(text) {
			t.Fatalf("the schedule line is wrong:\n%s", text)
		}
		contains(t, r.stdout, "daily at 02:30 server time", "the summary")
		if !r.exists("acme", "backups") {
			t.Fatal("the backups folder must exist for the first run")
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(filepath.Join(cronDir, "rentcar-backup-acme"))
			if err != nil {
				t.Fatal(err)
			}
			eq(t, info.Mode().Perm(), os.FileMode(0o644), "cron files must not be writable by others")
		}
	})
	t.Run("a chosen time", func(t *testing.T) {
		cronDir := t.TempDir()
		r := runProvision(t, script, []string{"CRON_DIR=" + filepath.ToSlash(cronDir)}, append(args, "--install-cron", "--backup-time", "23:05")...)
		eq(t, r.code, 0, "exit code: "+r.stderr)
		content, _ := os.ReadFile(filepath.Join(cronDir, "rentcar-backup-acme"))
		contains(t, string(content), "\n5 23 * * * root bash", "leading zeros are removed")
		contains(t, r.stdout, "daily at 23:05", "the summary")
	})
	t.Run("midnight", func(t *testing.T) {
		cronDir := t.TempDir()
		r := runProvision(t, script, []string{"CRON_DIR=" + filepath.ToSlash(cronDir)}, append(args, "--install-cron", "--backup-time", "00:00")...)
		eq(t, r.code, 0, "exit code: "+r.stderr)
		content, _ := os.ReadFile(filepath.Join(cronDir, "rentcar-backup-acme"))
		contains(t, string(content), "\n0 0 * * * root bash", "midnight")
	})
	t.Run("nothing is scheduled without the flag", func(t *testing.T) {
		cronDir := t.TempDir()
		r := runProvision(t, script, []string{"CRON_DIR=" + filepath.ToSlash(cronDir)}, args...)
		eq(t, r.code, 0, "exit code: "+r.stderr)
		eq(t, len(listBackups(t, cronDir)), 0, "no cron file")
		contains(t, r.stdout, "none scheduled", "the summary says so")
		if !r.exists("acme", "backups") {
			t.Fatal("the backups folder exists for manual backups too")
		}
	})
	t.Run("a bad time is rejected before anything is created", func(t *testing.T) {
		for _, bad := range []string{"25:00", "2:30", "02:60", "noon", "0230", "02:30:00", "-1:00"} {
			cronDir := t.TempDir()
			r := runProvision(t, script, []string{"CRON_DIR=" + filepath.ToSlash(cronDir)}, append(args, "--install-cron", "--backup-time", bad)...)
			eq(t, r.code, 2, bad+": exit code")
			entries, _ := os.ReadDir(r.root)
			eq(t, len(entries), 0, bad+": no folder")
			eq(t, len(listBackups(t, cronDir)), 0, bad+": no cron file")
		}
	})
	t.Run("a cron folder that cannot be written is rejected before anything is created", func(t *testing.T) {
		missing := filepath.ToSlash(filepath.Join(t.TempDir(), "no-such-folder"))
		r := runProvision(t, script, []string{"CRON_DIR=" + missing}, append(args, "--install-cron")...)
		eq(t, r.code, 2, "exit code")
		contains(t, r.stderr, "cannot write to", "stderr")
		entries, _ := os.ReadDir(r.root)
		eq(t, len(entries), 0, "no folder")
	})
	t.Run("a failed provisioning leaves no schedule behind", func(t *testing.T) {
		cronDir := t.TempDir()
		r := runProvision(t, script, []string{"CRON_DIR=" + filepath.ToSlash(cronDir), "FAKE_CURL_FAILS=1"}, append(args, "--install-cron")...)
		eq(t, r.code, 1, "exit code")
		eq(t, len(listBackups(t, cronDir)), 0, "no cron file for a partner that did not come up")
	})
}

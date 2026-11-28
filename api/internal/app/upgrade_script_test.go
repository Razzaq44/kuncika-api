package app_test

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func upgradeScript(t *testing.T) string {
	t.Helper()
	provisionScript(t)
	script, err := filepath.Abs("../../../scripts/upgrade.sh")
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func provisionPartner(t *testing.T, args ...string) provisionResult {
	t.Helper()
	r := runProvision(t, provisionScript(t), nil, append([]string{"acme", "--superadmin-email", "owner@acme.test"}, args...)...)
	eq(t, r.code, 0, "provisioning: "+r.stderr)
	return r
}

func runUpgrade(t *testing.T, partner provisionResult, env []string, args ...string) provisionResult {
	t.Helper()
	env = append([]string{"PROVISION_ROOT=" + filepath.ToSlash(partner.root)}, env...)
	result := runProvision(t, upgradeScript(t), env, append([]string{"acme"}, args...)...)
	result.root = partner.root
	return result
}

func backups(t *testing.T, partner provisionResult) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(partner.root, "acme", "backups", "*.sql.gz"))
	return files
}

func savedConfigurations(partner provisionResult) []string {
	files, _ := filepath.Glob(filepath.Join(partner.root, "acme", "docker-compose.yml.before-*"))
	return files
}

func gunzip(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

const (
	oldImage = "ghcr.io/acme/rentcar-api:v1.0.0"
	newImage = "ghcr.io/acme/rentcar-api:v1.1.0"
)

func TestUpgradeHelp(t *testing.T) {
	r := runProvision(t, upgradeScript(t), nil, "--help")
	eq(t, r.code, 0, "exit code")
	contains(t, r.stderr, "usage: upgrade.sh", "help")
	eq(t, r.log, "", "docker was not called")
}

func TestUpgradeRejectsBadArguments(t *testing.T) {
	partner := provisionPartner(t, "--image", oldImage)
	before := partner.file(t, "acme", "docker-compose.yml")

	cases := map[string][]string{
		"no arguments":                  {},
		"two slugs":                     {"acme", "beta"},
		"upper-case slug":               {"Acme", "--image", newImage},
		"slug that tries a path":        {"../acme", "--image", newImage},
		"unknown option":                {"acme", "--force"},
		"image without a value":         {"acme", "--image"},
		"image with an empty one":       {"acme", "--image", ""},
		"image with a space":            {"acme", "--image", "ghcr.io/a b:v1"},
		"image with a hash":             {"acme", "--image", "ghcr.io/a#b:v1"},
		"image with a quote":            {"acme", "--image", `ghcr.io/a"b:v1`},
		"image with a command":          {"acme", "--image", "$(id)"},
		"image starting with a /":       {"acme", "--image", "/etc/passwd"},
		"a partner that does not exist": {"nobody", "--image", newImage},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			r := runProvision(t, upgradeScript(t), []string{"PROVISION_ROOT=" + filepath.ToSlash(partner.root)}, args...)
			eq(t, r.code, 2, "exit code")
			if r.stderr == "" {
				t.Fatal("an error message is expected")
			}
			lacks(t, r.log, " exec ", "no backup is attempted")
			lacks(t, r.log, " up ", "nothing is started")
		})
	}
	t.Run("a partner running a published image must be told which version", func(t *testing.T) {
		r := runUpgrade(t, partner, nil)
		eq(t, r.code, 2, "exit code")
		contains(t, r.stderr, "pass --image to choose the version", "error")
		lacks(t, r.log, " exec ", "no backup is attempted")
	})
	t.Run("a folder that provision.sh did not create", func(t *testing.T) {
		if err := os.Remove(filepath.Join(partner.root, "acme", "partner.conf")); err != nil {
			t.Fatal(err)
		}
		r := runUpgrade(t, partner, nil, "--image", newImage)
		eq(t, r.code, 2, "exit code")
		contains(t, r.stderr, "was not provisioned", "error")
	})
	eq(t, partner.file(t, "acme", "docker-compose.yml"), before, "the configuration is untouched")
}

func TestUpgradeToANewImage(t *testing.T) {
	partner := provisionPartner(t, "--image", oldImage, "--domain", "api.acme.test")
	oldCompose, oldEnv := partner.file(t, "acme", "docker-compose.yml"), partner.file(t, "acme", ".env")

	r := runUpgrade(t, partner, []string{"FAKE_VERSION=v1.1.0"}, "--image", newImage)
	eq(t, r.code, 0, "exit code: "+r.stderr)

	lines := strings.Split(strings.TrimSpace(r.log), "\n")
	execIndex, upIndex := -1, -1
	for index, line := range lines {
		switch {
		case strings.Contains(line, " exec -T db pg_dump -U rentcar -d rentcar"):
			execIndex = index
		case strings.Contains(line, " up -d --remove-orphans"):
			upIndex = index
		}
	}
	if execIndex < 0 || upIndex < execIndex {
		t.Fatalf("the backup must come before the new version starts: %v", lines)
	}
	lacks(t, r.log, "--build", "a published image is not rebuilt")

	compose := r.file(t, "acme", "docker-compose.yml")
	eq(t, strings.Count(compose, `image: "`+newImage+`"`), 2, "migrate and api run the new image")
	lacks(t, compose, oldImage, "the old image is gone")
	eq(t, strings.ReplaceAll(compose, newImage, oldImage), oldCompose, "only the image lines changed")
	contains(t, compose, "image: postgres:16-alpine", "the database is not touched")
	contains(t, compose, "image: caddy:2-alpine", "Caddy is not touched")
	eq(t, r.file(t, "acme", ".env"), oldEnv, "the secrets are untouched")
	eq(t, r.file(t, "acme", "partner.conf"), "slug=acme\nport=8080\nimage="+newImage+"\n", "partner.conf")

	saved := savedConfigurations(r)
	eq(t, len(saved), 1, "one saved configuration")
	content, _ := os.ReadFile(saved[0])
	eq(t, strings.ReplaceAll(string(content), "\r", ""), oldCompose, "the saved configuration is the previous one")

	files := backups(t, r)
	eq(t, len(files), 1, "one backup")
	contains(t, gunzip(t, files[0]), "CREATE TABLE users", "the backup holds the dump")
	if runtime.GOOS != "windows" {
		info, err := os.Stat(files[0])
		if err != nil {
			t.Fatal(err)
		}
		eq(t, info.Mode().Perm(), os.FileMode(0o600), "backup mode")
	}

	contains(t, r.stdout, `Partner "acme" is upgraded.`, "summary")
	contains(t, r.stdout, "Image:    "+newImage+" (was "+oldImage+")", "summary")
	contains(t, r.stdout, "Version:  v1.1.0", "the version the API reports")
	contains(t, r.stdout, files[0][strings.LastIndex(files[0], "pre-upgrade-"):], "the backup is named in the summary")

	t.Run("a second upgrade keeps its own backup and saved configuration", func(t *testing.T) {
		again := runUpgrade(t, partner, []string{"FAKE_VERSION=v1.2.0"}, "--image", "ghcr.io/acme/rentcar-api:v1.2.0")
		eq(t, again.code, 0, "exit code: "+again.stderr)
		eq(t, len(backups(t, partner)), 2, "two backups")
		eq(t, len(savedConfigurations(partner)), 2, "two saved configurations")
		contains(t, again.stdout, "(was "+newImage+")", "the previous image is the one before")
	})
}

func TestUpgradeFromACheckout(t *testing.T) {
	partner := provisionPartner(t)
	oldCompose := partner.file(t, "acme", "docker-compose.yml")

	t.Run("without --image the checkout is rebuilt", func(t *testing.T) {
		r := runUpgrade(t, partner, nil)
		eq(t, r.code, 0, "exit code: "+r.stderr)
		contains(t, r.log, " up -d --build --remove-orphans", "rebuild")
		eq(t, partner.file(t, "acme", "docker-compose.yml"), oldCompose, "the configuration is unchanged")
		eq(t, partner.file(t, "acme", "partner.conf"), "slug=acme\nport=8080\nimage=build\n", "partner.conf")
		contains(t, r.stdout, "Image:    rebuilt from the checkout (was build)", "summary")
	})
	t.Run("a failed rebuild cannot be rolled back", func(t *testing.T) {
		r := runUpgrade(t, partner, []string{"FAKE_CURL_FAILS=1"})
		eq(t, r.code, 1, "exit code")
		contains(t, r.stderr, "no previous image to return to", "stderr")
		eq(t, partner.file(t, "acme", "docker-compose.yml"), oldCompose, "the configuration is unchanged")
	})
	t.Run("--image moves a checkout partner to a published image", func(t *testing.T) {
		r := runUpgrade(t, partner, nil, "--image", newImage)
		eq(t, r.code, 0, "exit code: "+r.stderr)
		compose := partner.file(t, "acme", "docker-compose.yml")
		eq(t, strings.Count(compose, `image: "`+newImage+`"`), 2, "both services use the image")
		lacks(t, compose, "build:", "no build entry remains")
		eq(t, partner.file(t, "acme", "partner.conf"), "slug=acme\nport=8080\nimage="+newImage+"\n", "partner.conf")
		saved := savedConfigurations(partner)
		content, _ := os.ReadFile(saved[len(saved)-1])
		if !regexp.MustCompile(`build: ".+/api"`).Match(content) {
			t.Fatal("the saved configuration keeps the build entry")
		}
	})
}

func TestUpgradeStopsWhenTheBackupFails(t *testing.T) {
	partner := provisionPartner(t, "--image", oldImage)
	before := partner.file(t, "acme", "docker-compose.yml")

	r := runUpgrade(t, partner, []string{"FAKE_FAIL_ON=pg_dump"}, "--image", newImage)
	eq(t, r.code, 1, "exit code")
	contains(t, r.stderr, "the backup failed; nothing was changed", "stderr")
	lacks(t, r.log, " up ", "the stack is not touched")
	eq(t, partner.file(t, "acme", "docker-compose.yml"), before, "the configuration is untouched")
	eq(t, len(backups(t, partner)), 0, "no empty backup is left behind")
	eq(t, len(savedConfigurations(partner)), 0, "nothing was saved")
}

func TestUpgradeStopsWhenTheDumpIsEmpty(t *testing.T) {
	partner := provisionPartner(t, "--image", oldImage)
	before := partner.file(t, "acme", "docker-compose.yml")

	r := runUpgrade(t, partner, []string{"FAKE_EMPTY_DUMP=1"}, "--image", newImage)
	eq(t, r.code, 1, "exit code")
	contains(t, r.stderr, "the backup failed; nothing was changed", "stderr")
	lacks(t, r.log, " up ", "the stack is not touched")
	eq(t, partner.file(t, "acme", "docker-compose.yml"), before, "the configuration is untouched")
	eq(t, len(backups(t, partner)), 0, "an empty backup is not kept")
}

func TestUpgradeRollsBack(t *testing.T) {
	partner := provisionPartner(t, "--image", oldImage)
	before := partner.file(t, "acme", "docker-compose.yml")

	t.Run("a version that never becomes healthy", func(t *testing.T) {
		r := runUpgrade(t, partner, []string{"FAKE_BAD_IMAGE=v1.1.0"}, "--image", newImage)
		eq(t, r.code, 1, "exit code")
		contains(t, r.stderr, "restoring the previous configuration", "stderr")
		contains(t, r.stderr, "rolled back, the previous version is running again", "stderr")
		contains(t, r.stderr, "The database was not restored", "stderr")
		eq(t, partner.file(t, "acme", "docker-compose.yml"), before, "the previous configuration is back")
		eq(t, partner.file(t, "acme", "partner.conf"), "slug=acme\nport=8080\nimage="+oldImage+"\n", "partner.conf still names the running image")
		eq(t, strings.Count(r.log, " up -d --remove-orphans"), 2, "the new version and then the previous one were started")
		eq(t, len(backups(t, partner)), 1, "the backup stays")
		lacks(t, r.stdout, "is upgraded", "no success summary")
	})
	t.Run("a rollback that fails too", func(t *testing.T) {
		r := runUpgrade(t, partner, []string{"FAKE_FAIL_ON= up -d"}, "--image", newImage)
		eq(t, r.code, 1, "exit code")
		contains(t, r.stderr, "the rollback did not come up either", "stderr")
		contains(t, r.stderr, "restore the database from", "stderr")
		eq(t, partner.file(t, "acme", "docker-compose.yml"), before, "the previous configuration is back")
	})
}

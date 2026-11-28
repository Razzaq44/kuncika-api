package app_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"go-rent/api/internal/platform"
)

func TestHealthzReportsTheVersion(t *testing.T) {
	recorder := httptest.NewRecorder()
	testRouter.ServeHTTP(recorder, httptest.NewRequest("GET", "/healthz", nil))
	eq(t, recorder.Code, 200, "status")
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	eq(t, body["status"], any("ok"), "status field")
	eq(t, body["version"], any(platform.Version), "version field")
}

func TestTheVersionCanBeSetAtBuildTime(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH")
	}
	binary := filepath.Join(t.TempDir(), "api.exe")
	build := exec.Command(goBinary, "build", "-ldflags", "-X go-rent/api/internal/platform.Version=v9.8.7", "-o", binary, "../../cmd/api")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, output)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	server := exec.Command(binary)
	server.Env = append(os.Environ(), "DATABASE_URL="+testDatabaseURL, "JWT_SECRET="+testSecret+testSecret+testSecret+testSecret, fmt.Sprintf("PORT=%d", port))
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		server.Process.Kill()
		server.Wait()
	}()

	var version any
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
		if err == nil {
			content, _ := io.ReadAll(response.Body)
			response.Body.Close()
			var body map[string]any
			if json.Unmarshal(content, &body) == nil {
				version = body["version"]
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	eq(t, version, any("v9.8.7"), "the version set by -ldflags")
}

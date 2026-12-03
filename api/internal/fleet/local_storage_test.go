package fleet

import (
	"context"
	"testing"
)

func TestLocalStorageKeepsFilesInsideItsFolder(t *testing.T) {
	storage := NewLocalStorage(t.TempDir())
	ctx := context.Background()
	if _, err := storage.Upload(ctx, "members/a/ktp.png", "image/png", []byte("\x89PNG\r\n\x1a\n")); err != nil {
		t.Fatal(err)
	}
	data, contentType, err := storage.Download(ctx, "members/a/ktp.png")
	if err != nil || len(data) == 0 || contentType != "image/png" {
		t.Fatalf("download: %d %q %v", len(data), contentType, err)
	}
	if err := storage.Delete(ctx, "members/a/ktp.png"); err != nil {
		t.Fatal(err)
	}
	if err := storage.Delete(ctx, "members/a/ktp.png"); err != nil {
		t.Fatalf("deleting a missing file is fine: %v", err)
	}
	for _, bad := range []string{"../outside", "a/../../outside", "", "/etc/passwd"} {
		if _, err := storage.Upload(ctx, bad, "image/png", []byte("x")); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
}

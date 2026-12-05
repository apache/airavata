package ssh

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A directory written by WriteTar and unpacked by ExtractTar comes back with the same
// files, nested ones and empty directories included.
func TestTarRoundTrip(t *testing.T) {
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "nested", "deeper"), 0o755))
	must(os.MkdirAll(filepath.Join(src, "empty"), 0o755))
	must(os.WriteFile(filepath.Join(src, "top.txt"), []byte("top"), 0o644))
	must(os.WriteFile(filepath.Join(src, "nested", "deeper", "model.bin"), []byte("weights"), 0o600))

	var buf bytes.Buffer
	must(WriteTar(src, &buf))
	dst := filepath.Join(t.TempDir(), "out")
	must(ExtractTar(&buf, dst))

	for path, want := range map[string]string{"top.txt": "top", "nested/deeper/model.bin": "weights"} {
		got, err := os.ReadFile(filepath.Join(dst, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	if info, err := os.Stat(filepath.Join(dst, "empty")); err != nil || !info.IsDir() {
		t.Errorf("empty directory not recreated: %v", err)
	}
}

// An archive entry that would land outside the destination is refused.
func TestExtractTarRefusesEscape(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "../escaped.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte("x"))
	tw.Close()

	parent := t.TempDir()
	if err := ExtractTar(&buf, filepath.Join(parent, "out")); err == nil {
		t.Error("entry outside the destination was accepted")
	}
	if _, err := os.Stat(filepath.Join(parent, "escaped.txt")); err == nil {
		t.Error("entry outside the destination was written")
	}
}

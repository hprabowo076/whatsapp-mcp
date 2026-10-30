package paths

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteQRFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "qr.png")
	os.WriteFile(p+".tmp", []byte("stale"), 0o644) // leftover with a loose mode
	if err := WriteQRFile(p, "2@abc,def,ghi"); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", st.Mode().Perm())
	}
	b, _ := os.ReadFile(p)
	if !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatal("not a PNG")
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
	RemoveQRFile(p)
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("qr.png not removed")
	}
	RemoveQRFile(p) // idempotent
}

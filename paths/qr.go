package paths

import (
	"os"

	"github.com/skip2/go-qrcode"
)

// WriteQRFile renders code as a PNG at path, mode 0600, atomically: the
// reader sees the previous file or the complete new one, never half a PNG.
// A QR is an account takeover, so the mode is not go-qrcode WriteFile's 0644.
func WriteQRFile(path, code string) error {
	png, err := qrcode.Encode(code, qrcode.Low, 256)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, png, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil { // WriteFile keeps the mode of a leftover tmp
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// RemoveQRFile deletes the QR (and a leftover temp file); a missing file is fine.
func RemoveQRFile(path string) {
	os.Remove(path)
	os.Remove(path + ".tmp")
}

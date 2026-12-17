package craft

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// FuzzScanArchive writes arbitrary bytes as a zip or tar.gz and scans
// it. It must never panic or hang; the size cap is small.
func FuzzScanArchive(f *testing.F) {
	var tb bytes.Buffer
	gz := gzip.NewWriter(&tb)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "index.html", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("ok"))
	_ = tw.Close()
	_ = gz.Close()
	f.Add(tb.Bytes(), false)
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("sub/a.js")
	_, _ = w.Write([]byte("1"))
	_ = zw.Close()
	f.Add(zb.Bytes(), true)
	f.Add([]byte("PK\x03\x04junk"), true)
	f.Add([]byte{0x1f, 0x8b, 8, 0}, false)
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, data []byte, isZip bool) {
		if len(data) > 1<<16 {
			t.Skip()
		}
		name := "a.tar.gz"
		if isZip {
			name = "a.zip"
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = scanArchive(p, name, 1<<16)
	})
}

package engine

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDownloadFileResumableHTTP416AndZipSymlinkGuard(t *testing.T) {
	var hits atomic.Int32
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			n := hits.Add(1)
			if n == 1 && r.Header.Get("Range") != "" {
				return &http.Response{
					StatusCode: http.StatusRequestedRangeNotSatisfiable,
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
			body := "hello-binary"
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(body)),
				Body:          io.NopCloser(strings.NewReader(body)),
			}, nil
		}),
	}

	tmp := t.TempDir()
	dest := filepath.Join(tmp, "tool.zip")
	if err := os.WriteFile(dest+".part", []byte("stale-part-longer-than-remote"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := downloadFileResumable(context.Background(), client, "https://example.test/tool.zip", dest, 0o644, nil); err != nil {
		t.Fatalf("downloadFileResumable 416 recovery failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "hello-binary" {
		t.Fatalf("unexpected downloaded content %q err=%v", string(got), err)
	}

	// Symlink entry inside ZIP must be rejected.
	zipPath := filepath.Join(tmp, "sym.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	hdr := &zip.FileHeader{Name: "ffmpeg", Method: zip.Deflate}
	hdr.SetMode(os.ModeSymlink | 0o777)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("/etc/passwd"))
	_ = zw.Close()
	_ = zf.Close()

	if err := extractSingleBinaryFromZip(zipPath, "ffmpeg", filepath.Join(tmp, "ffmpeg")); !errors.Is(err, ErrUnsafeArchive) {
		t.Fatalf("expected ErrUnsafeArchive for symlink entry, got %v", err)
	}
}

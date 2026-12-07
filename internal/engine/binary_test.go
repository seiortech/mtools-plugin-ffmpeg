package engine

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/seiortech/mtools-sdk/bindiscover"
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

type fakeDiscoverer struct {
	gotSpec bindiscover.Spec
	results []bindiscover.Candidate
}

func (f *fakeDiscoverer) Discover(_ context.Context, spec bindiscover.Spec) []bindiscover.Candidate {
	f.gotSpec = spec
	return f.results
}

func TestDiscoverFFmpegWithAndFindCompanionFFprobe(t *testing.T) {
	tmp := t.TempDir()
	ffName, fpName := "ffmpeg", "ffprobe"
	if runtime.GOOS == "windows" {
		ffName, fpName = "ffmpeg.exe", "ffprobe.exe"
	}
	ffPath := filepath.Join(tmp, ffName)
	fpPath := filepath.Join(tmp, fpName)
	if err := os.WriteFile(ffPath, []byte("ff"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Without ffprobe sibling -> empty string.
	if got := FindCompanionFFprobe(ffPath); got != "" {
		t.Fatalf("expected empty companion ffprobe when absent, got %q", got)
	}
	// With ffprobe sibling -> returns clean absolute path.
	if err := os.WriteFile(fpPath, []byte("fp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindCompanionFFprobe(ffPath); got != fpPath {
		t.Fatalf("FindCompanionFFprobe = %q, want %q", got, fpPath)
	}
	// Relative path rejected.
	if got := FindCompanionFFprobe("relative/ffmpeg"); got != "" {
		t.Fatalf("expected empty for relative path, got %q", got)
	}

	fake := &fakeDiscoverer{
		results: []bindiscover.Candidate{
			{Path: ffPath, CanonicalPath: ffPath, Source: bindiscover.SourceSharedTools, Version: "7.1.1"},
		},
	}
	got := DiscoverFFmpegWith(context.Background(), fake, ffPath, tmp, tmp)
	if len(got) != 1 || got[0].Path != ffPath {
		t.Fatalf("unexpected candidates: %+v", got)
	}
	if len(fake.gotSpec.Names) != 1 || fake.gotSpec.Names[0] != "ffmpeg" || !fake.gotSpec.ProbeVersion {
		t.Fatalf("unexpected discovery spec: %+v", fake.gotSpec)
	}
	if len(fake.gotSpec.VersionArgs) != 1 || fake.gotSpec.VersionArgs[0] != "-version" {
		t.Fatalf("unexpected version args: %+v", fake.gotSpec.VersionArgs)
	}
}

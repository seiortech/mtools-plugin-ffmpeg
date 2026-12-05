package engine

import (
	"strings"
	"sync"

	"github.com/seiortech/mtools-sdk/pluginapi"
)

const defaultTailBufferBytes = 64 * 1024

// TailBuffer is a thread-safe bounded ring-like writer that retains the most
// recent maxBytes written without ever blocking or returning an error.
type TailBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      []byte
}

// NewTailBuffer constructs a TailBuffer retaining up to maxBytes (defaulting to 64 KiB).
func NewTailBuffer(maxBytes int) *TailBuffer {
	if maxBytes <= 0 {
		maxBytes = defaultTailBufferBytes
	}
	return &TailBuffer{maxBytes: maxBytes}
}

// Write appends p, trimming older bytes if the buffer exceeds maxBytes.
// It always returns len(p), nil so subprocess stderr pipes drain cleanly to EOF.
func (t *TailBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(p) >= t.maxBytes {
		t.buf = append(t.buf[:0], p[len(p)-t.maxBytes:]...)
		return len(p), nil
	}
	total := len(t.buf) + len(p)
	if total > t.maxBytes {
		drop := total - t.maxBytes
		copy(t.buf, t.buf[drop:])
		t.buf = t.buf[:len(t.buf)-drop]
	}
	t.buf = append(t.buf, p...)
	return len(p), nil
}

// String returns the retained tail bytes as a string.
func (t *TailBuffer) String() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// ExtractLastErrorLine returns the last non-empty trimmed line from stderr,
// redacted and truncated UTF-8 safely to 220 bytes.
func ExtractLastErrorLine(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l != "" {
			return pluginapi.TruncateUTF8(pluginapi.RedactString(l), 220)
		}
	}
	return ""
}

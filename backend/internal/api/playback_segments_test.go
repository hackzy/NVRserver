package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMP4Playable(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		data []byte
		want bool
	}{
		{"faststart.mp4", append([]byte("ftypmoov"), make([]byte, 128)...), true},
		{"open.mp4", append([]byte("ftypmdat"), make([]byte, 2*1024*1024)...), false},
		{"tail.mp4", append(append([]byte("ftypmdat"), make([]byte, 2*1024*1024)...), []byte("moov")...), true},
	}
	for _, tc := range cases {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, tc.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := mp4Playable(p); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

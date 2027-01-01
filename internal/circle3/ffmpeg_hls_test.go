package circle3

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFFmpegHLSABRLocal(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found, skipping TestFFmpegHLSABRLocal")
	}

	outDir := t.TempDir()
	mp4Path := filepath.Join(outDir, "test.mp4")

	ctx := context.Background()
	if err := GenerateTestMP4(ctx, mp4Path); err != nil {
		t.Fatalf("GenerateTestMP4 failed: %v", err)
	}

	hlsDir := filepath.Join(outDir, "hls")
	res, err := TranscodeHLSABR(ctx, mp4Path, hlsDir)
	if err != nil {
		t.Fatalf("TranscodeHLSABR failed: %v", err)
	}

	if !strings.Contains(res.MasterPlaylist, "#EXTM3U") {
		t.Errorf("master playlist missing #EXTM3U")
	}
	if !strings.Contains(res.MasterPlaylist, "RESOLUTION=640x360") {
		t.Errorf("master playlist missing 360p resolution")
	}
	if !strings.Contains(res.MasterPlaylist, "RESOLUTION=1280x720") {
		t.Errorf("master playlist missing 720p resolution")
	}

	for _, vp := range res.VariantPlaylists {
		b, err := os.ReadFile(filepath.Clean(vp))
		if err != nil {
			t.Fatalf("failed to read variant playlist %s: %v", vp, err)
		}
		if !strings.Contains(string(b), "#EXTINF:") {
			t.Errorf("variant playlist %s missing #EXTINF:", vp)
		}
	}

	if len(res.SegmentFiles) == 0 {
		t.Fatalf("no segment files generated")
	}

	for _, ts := range res.SegmentFiles {
		info, err := os.Stat(ts)
		if err != nil {
			t.Fatalf("failed to stat segment %s: %v", ts, err)
		}
		if info.Size() == 0 {
			t.Errorf("segment file %s has 0 bytes", ts)
		}
	}
}

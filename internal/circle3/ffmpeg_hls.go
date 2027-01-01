// Package circle3 provides third-party wrappers.
package circle3

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type HLSResult struct {
	MasterPlaylistPath string
	MasterPlaylist     string
	VariantPlaylists   []string
	SegmentFiles       []string
}

func GenerateTestMP4(ctx context.Context, outPath string) error {
	/* #nosec G204 */ cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "testsrc=duration=2:size=640x360:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-shortest",
		filepath.Clean(outPath),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg GenerateTestMP4 failed: %w\n%s", err, string(out))
	}
	return nil
}

func TranscodeHLSABR(ctx context.Context, inputMP4Path, outDir string) (HLSResult, error) {
	dir360 := filepath.Join(outDir, "360p")
	dir720 := filepath.Join(outDir, "720p")

	if err := os.MkdirAll(dir360, 0o750); err != nil {
		return HLSResult{}, err
	}
	if err := os.MkdirAll(dir720, 0o750); err != nil {
		return HLSResult{}, err
	}

	/* #nosec G204 */
	cmd360 := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-i", filepath.Clean(inputMP4Path),
		"-vf", "scale=w=640:h=360",
		"-c:v", "libx264", "-b:v", "800k", "-maxrate", "856k", "-bufsize", "1200k",
		"-c:a", "aac", "-b:a", "96k",
		"-f", "hls",
		"-hls_time", "1",
		"-hls_list_size", "0",
		"-hls_segment_filename", filepath.Clean(filepath.Join(dir360, "seg_%03d.ts")),
		filepath.Clean(filepath.Join(dir360, "index.m3u8")),
	)
	if out, err := cmd360.CombinedOutput(); err != nil {
		return HLSResult{}, fmt.Errorf("ffmpeg 360p failed: %w\n%s", err, string(out))
	}

	/* #nosec G204 */
	cmd720 := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-i", filepath.Clean(inputMP4Path),
		"-vf", "scale=w=1280:h=720",
		"-c:v", "libx264", "-b:v", "2400k", "-maxrate", "2568k", "-bufsize", "3600k",
		"-c:a", "aac", "-b:a", "128k",
		"-f", "hls",
		"-hls_time", "1",
		"-hls_list_size", "0",
		"-hls_segment_filename", filepath.Clean(filepath.Join(dir720, "seg_%03d.ts")),
		filepath.Clean(filepath.Join(dir720, "index.m3u8")),
	)
	if out, err := cmd720.CombinedOutput(); err != nil {
		return HLSResult{}, fmt.Errorf("ffmpeg 720p failed: %w\n%s", err, string(out))
	}

	masterContent := "#EXTM3U\n" +
		"#EXT-X-VERSION:3\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360\n" +
		"360p/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=2400000,RESOLUTION=1280x720\n" +
		"720p/index.m3u8\n"

	masterPath := filepath.Join(outDir, "master.m3u8")
	if err := os.WriteFile(masterPath, []byte(masterContent), 0o600); err != nil {
		return HLSResult{}, err
	}

	var res HLSResult
	res.MasterPlaylistPath = masterPath
	res.MasterPlaylist = masterContent
	res.VariantPlaylists = []string{
		filepath.Clean(filepath.Join(dir360, "index.m3u8")),
		filepath.Clean(filepath.Join(dir720, "index.m3u8")),
	}

	for _, pOut := range []string{dir360, dir720} {
		entries, _ := os.ReadDir(pOut)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".ts") {
				res.SegmentFiles = append(res.SegmentFiles, filepath.Join(pOut, e.Name()))
			}
		}
	}

	return res, nil
}

package blueprints_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/internal/circle3"
)

type transcodeWorker struct {
	s3c    *circle3.S3Client
	server *http.Client
	url    string
}

func (w *transcodeWorker) Send(ctx context.Context, event platform.Outbound, delivery platform.Delivery) error {
	var payload struct {
		VideoID      string `json:"videoId"`
		RawObjectKey string `json:"rawObjectKey"`
	}
	if err := json.Unmarshal(event.Body, &payload); err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "transcode-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inputPath := filepath.Join(tmpDir, "input.mp4")

	rawKey := event.Tenant + "/" + strings.TrimLeft(payload.RawObjectKey, "/")
	rc, err := w.s3c.GetObject(ctx, rawKey)
	if err != nil {
		return err
	}
	f, err := os.Create(filepath.Clean(inputPath))
	if err != nil {
		_ = rc.Close()
		return err
	}
	_, err = io.Copy(f, rc)
	_ = f.Close()
	_ = rc.Close()
	if err != nil {
		return err
	}

	hlsDir := filepath.Join(tmpDir, "hls")
	if mkErr := os.Mkdir(hlsDir, 0750); mkErr != nil {
		return mkErr
	}

	res, err := circle3.TranscodeHLSABR(ctx, inputPath, hlsDir)
	if err != nil {
		return err
	}

	uploadFile := func(path string, cType string) error {
		file, opErr := os.Open(filepath.Clean(path))
		if opErr != nil {
			return opErr
		}
		defer func() { _ = file.Close() }()
		stat, _ := file.Stat()
		rel, relErr := filepath.Rel(hlsDir, path)
		if relErr != nil {
			return relErr
		}
		key := event.Tenant + "/hls/" + payload.VideoID + "/" + filepath.ToSlash(rel)
		return w.s3c.PutObject(ctx, key, cType, file, stat.Size())
	}

	if upErr := uploadFile(res.MasterPlaylistPath, "application/vnd.apple.mpegurl"); upErr != nil {
		return upErr
	}
	for _, p := range res.VariantPlaylists {
		if upErr := uploadFile(p, "application/vnd.apple.mpegurl"); upErr != nil {
			return upErr
		}
	}
	for _, p := range res.SegmentFiles {
		if upErr := uploadFile(p, "video/MP2T"); upErr != nil {
			return upErr
		}
	}

	// Call publish
	manifestKey := "hls/" + payload.VideoID + "/master.m3u8"
	publishBody := fmt.Sprintf(`{"manifestKey": "%s"}`, manifestKey)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, w.url+"/api/v1/videos/"+payload.VideoID+"/publish", strings.NewReader(publishBody))
	req.Header.Set("Authorization", "Bearer acme-token") // hack for test
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.server.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("unexpected status %d from publish", resp.StatusCode)
	}

	return nil
}

func TestTranscode09YouTubeABRFfmpegHLSMinIOPG17(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	minioEndpoint := os.Getenv("MINIO_ENDPOINT")
	if minioEndpoint == "" {
		t.Skip("MINIO_ENDPOINT unset")
	}
	pool := requirePG(t)

	s3c := circle3.NewS3Client(circle3.S3Config{
		Endpoint:  minioEndpoint,
		Region:    "us-east-1",
		Bucket:    "youtube-test",
		AccessKey: "minioadmin",
		SecretKey: "minioadmin",
	})
	if err := s3c.EnsureBucket(t.Context()); err != nil {
		t.Fatal(err)
	}

	tmpDir := t.TempDir()
	testMP4Path := filepath.Join(tmpDir, "test.mp4")
	if err := circle3.GenerateTestMP4(t.Context(), testMP4Path); err != nil {
		t.Fatal(err)
	}

	rawKey := "acme/raw/vid-1.mp4"
	f, err := os.Open(filepath.Clean(testMP4Path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	stat, _ := f.Stat()
	if putErr := s3c.PutObject(t.Context(), rawKey, "video/mp4", f, stat.Size()); putErr != nil {
		t.Fatal(putErr)
	}

	worker := &transcodeWorker{s3c: s3c}
	sinks := map[string]platform.Sink{
		"transcode-worker": worker,
	}

	svcs := app.Services{}
	server := startService(t, pool, svcs, sinks)
	worker.server = server.Client()
	worker.url = server.URL

	resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/videos/ingest", "acme-token", `{"title": "Test Video", "rawObjectKey": "raw/vid-1.mp4"}`)
	var out struct {
		VideoID string `json:"videoId"`
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&out); decErr != nil {
		t.Fatal(decErr)
	}
	_ = resp.Body.Close()

	// Wait for background outbox FFmpeg worker to publish manifest (up to 30s).
	admin := storetest.Admin(t, pool)
	deadline := time.Now().Add(30 * time.Second)
	published := false
	for time.Now().Before(deadline) {
		var status, manifest string
		qErr := admin.QueryRow(t.Context(), "SELECT status, manifest_key FROM public.video_assets WHERE id = $1 AND tenant = 'acme'", out.VideoID).Scan(&status, &manifest)
		if qErr != nil {
			t.Fatal(qErr)
		}
		if status == "published" {
			if manifest != "hls/"+out.VideoID+"/master.m3u8" {
				t.Fatalf("unexpected manifest key: %s", manifest)
			}
			published = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !published {
		t.Fatalf("timed out waiting for FFmpeg outbox worker to publish video %s", out.VideoID)
	}

	// Download master.m3u8 and verify
	rc, err := s3c.GetObject(t.Context(), "acme/hls/"+out.VideoID+"/master.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	content, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)
	if !strings.Contains(s, "#EXTM3U") {
		t.Fatalf("missing #EXTM3U in manifest: %s", s)
	}
	if !strings.Contains(s, "RESOLUTION=640x360") {
		t.Fatalf("missing 360p in manifest")
	}
	if !strings.Contains(s, "RESOLUTION=1280x720") {
		t.Fatalf("missing 720p in manifest")
	}
}

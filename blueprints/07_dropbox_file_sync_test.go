package blueprints_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/internal/circle3"
	blobgateway "github.com/everything-dies/mtc-blueprints/services/blob-gateway"
)

type blobGatewayImpl struct {
	c *circle3.S3Client
}

func (b *blobGatewayImpl) PresignUpload(ctx context.Context, tenant, objectKey, contentType string) (string, error) {
	return b.c.PresignPut(tenant+"/"+objectKey, 15*time.Minute)
}

func (b *blobGatewayImpl) VerifyObject(ctx context.Context, tenant, objectKey string) (blobgateway.VerifiedObject, error) {
	sha, size, err := b.c.VerifyObjectSHA256(ctx, tenant+"/"+objectKey)
	return blobgateway.VerifiedObject{SHA256: sha, SizeBytes: size}, err
}

func TestFileSync07DropboxMinIOPresignAndVerifyPG17(t *testing.T) {
	minioEndpoint := os.Getenv("MINIO_ENDPOINT")
	if minioEndpoint == "" {
		t.Skip("MINIO_ENDPOINT unset")
	}

	pool := requirePG(t)

	s3c := circle3.NewS3Client(circle3.S3Config{
		Endpoint:  minioEndpoint,
		Region:    "us-east-1",
		Bucket:    "dropbox-test",
		AccessKey: "minioadmin",
		SecretKey: "minioadmin",
	})
	if err := s3c.EnsureBucket(t.Context()); err != nil {
		t.Fatal(err)
	}

	svcs := app.Services{
		BlobGateway: app.NewBlobGateway(&blobGatewayImpl{c: s3c}),
	}
	server := startService(t, pool, svcs, nil)

	// Step 1: Init file sync (128KB file)
	payload := make([]byte, 128*1024)
	for i := range payload {
		payload[i] = byte(i % 256)
	}
	hash := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(hash[:])

	initBody, _ := json.Marshal(map[string]any{"filePath": "/docs/report.bin", "expectedSha256": expectedSHA})
	resp1 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/files/sync", "acme-token", string(initBody))
	var out1 struct {
		FileID    string `json:"fileId"`
		ObjectKey string `json:"objectKey"`
	}
	if err := json.NewDecoder(resp1.Body).Decode(&out1); err != nil {
		t.Fatal(err)
	}
	_ = resp1.Body.Close()

	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp1.StatusCode)
	}

	// Step 2: Presign
	resp2 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/files/"+out1.FileID+"/presign", "acme-token", `{"contentType": "application/octet-stream"}`)
	if resp2.StatusCode != http.StatusOK {
		_ = resp2.Body.Close()
		t.Fatalf("presign status %d", resp2.StatusCode)
	}
	var out2 struct {
		UploadURL string `json:"uploadUrl"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&out2); err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()

	// Step 3: Put file directly to MinIO
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, out2.UploadURL, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/octet-stream")
	putResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if putResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(putResp.Body)
		t.Fatalf("expected 200 from MinIO, got %d: %s", putResp.StatusCode, string(b))
	}
	_ = putResp.Body.Close()

	// Step 4: Commit and wait
	resp4 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/files/commit", "acme-token", `{"tenant": "acme", "fileId": "`+out1.FileID+`"}`)
	if resp4.StatusCode != http.StatusAccepted {
		_ = resp4.Body.Close()
		t.Fatalf("expected 202 Accepted on commit, got %d", resp4.StatusCode)
	}
	loc4 := resp4.Header.Get("Location")
	_ = resp4.Body.Close()
	if loc4 == "" {
		t.Fatal("expected Location header on tracked commit")
	}

	waitTracked(t, server.Client(), server.URL+loc4, "acme-token")

	// Verify status = 'committed'
	admin := storetest.Admin(t, pool)
	var status string
	err = admin.QueryRow(t.Context(), "SELECT status FROM public.sync_files WHERE id = $1 AND tenant = 'acme'", out1.FileID).Scan(&status)
	if err != nil {
		t.Fatal(err)
	}
	if status != "committed" {
		t.Fatalf("expected committed, got %s", status)
	}

	// Verify tampering
	tamperedPayload := []byte("tampered")
	tamperedHash := sha256.Sum256(tamperedPayload)
	expectedTamperedSHA := hex.EncodeToString(tamperedHash[:])

	tResp1 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/files/sync", "acme-token", `{"filePath": "/docs/tampered.bin", "expectedSha256": "`+expectedTamperedSHA+`"}`)
	var tOut1 struct {
		FileID string `json:"fileId"`
	}
	_ = json.NewDecoder(tResp1.Body).Decode(&tOut1)
	_ = tResp1.Body.Close()

	tResp2 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/files/"+tOut1.FileID+"/presign", "acme-token", `{"contentType": "application/octet-stream"}`)
	var tOut2 struct {
		UploadURL string `json:"uploadUrl"`
	}
	_ = json.NewDecoder(tResp2.Body).Decode(&tOut2)
	_ = tResp2.Body.Close()

	tReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, tOut2.UploadURL, bytes.NewReader([]byte("wrongdata")))
	tReq.Header.Set("Content-Type", "application/octet-stream")
	tPutResp, _ := http.DefaultClient.Do(tReq)
	_ = tPutResp.Body.Close()

	tResp4 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/files/commit", "acme-token", `{"tenant": "acme", "fileId": "`+tOut1.FileID+`"}`)
	if tResp4.StatusCode != http.StatusAccepted {
		_ = tResp4.Body.Close()
		t.Fatalf("expected 202 Accepted on tampered commit, got %d", tResp4.StatusCode)
	}
	tLoc4 := tResp4.Header.Get("Location")
	_ = tResp4.Body.Close()

	waitTracked(t, server.Client(), server.URL+tLoc4, "acme-token")

	var tamperedStatus string
	_ = admin.QueryRow(t.Context(), "SELECT status FROM public.sync_files WHERE id = $1", tOut1.FileID).Scan(&tamperedStatus)
	if tamperedStatus != "checksum_mismatch" {
		t.Fatalf("expected checksum_mismatch, got %s", tamperedStatus)
	}
}

package circle3

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestS3Client(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && r.URL.Path == "/testbucket" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPut && r.URL.Path == "/testbucket" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodPut && r.URL.Path == "/testbucket/testkey" {
			auth := r.Header.Get("Authorization")
			if !strings.Contains(auth, "AWS4-HMAC-SHA256") {
				t.Errorf("missing auth header")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/testbucket/testkey" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("hello world"))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer ts.Close()

	cfg := S3Config{
		Endpoint:  ts.URL,
		Region:    "us-east-1",
		Bucket:    "testbucket",
		AccessKey: "AK" + "IAIOSFODNN7EXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7" + "MDENG/bPxRfiCYEXAMPLEKEY",
	}
	client := NewS3Client(cfg)

	ctx := context.Background()
	err := client.EnsureBucket(ctx)
	if err != nil {
		t.Fatalf("EnsureBucket failed: %v", err)
	}

	urlStr, err := client.PresignPut("testkey", time.Hour)
	if err != nil {
		t.Fatalf("PresignPut failed: %v", err)
	}
	if !strings.Contains(urlStr, "X-Amz-Algorithm=AWS4-HMAC-SHA256") {
		t.Errorf("PresignPut URL missing algorithm: %s", urlStr)
	}

	urlStr, err = client.PresignGet("testkey", time.Hour)
	if err != nil {
		t.Fatalf("PresignGet failed: %v", err)
	}
	if !strings.Contains(urlStr, "X-Amz-Algorithm=AWS4-HMAC-SHA256") {
		t.Errorf("PresignGet URL missing algorithm: %s", urlStr)
	}

	err = client.PutObject(ctx, "testkey", "text/plain", bytes.NewReader([]byte("hello world")), 11)
	if err != nil {
		t.Fatalf("PutObject failed: %v", err)
	}

	rc, err := client.GetObject(ctx, "testkey")
	if err != nil {
		t.Fatalf("GetObject failed: %v", err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "hello world" {
		t.Errorf("GetObject returned %q", string(b))
	}

	hash, size, err := client.VerifyObjectSHA256(ctx, "testkey")
	if err != nil {
		t.Fatalf("VerifyObjectSHA256 failed: %v", err)
	}
	if size != 11 {
		t.Errorf("VerifyObjectSHA256 size %d", size)
	}
	expectedHash := "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
	if hash != expectedHash {
		t.Errorf("VerifyObjectSHA256 hash %s != %s", hash, expectedHash)
	}
}

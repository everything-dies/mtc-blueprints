package circle3

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

type S3Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

type S3Client struct {
	config S3Config
	http   *http.Client
}

func NewS3Client(cfg S3Config) *S3Client {
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return &S3Client{
		config: cfg,
		http:   &http.Client{Timeout: 30 * time.Second},
	}
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func hashSHA256(data []byte) string {
	h := sha256.New()
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *S3Client) getSignatureKey(dateStamp string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+c.config.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, c.config.Region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	return kSigning
}

func uriEncode(s string, encodeSlash bool) string {
	var buf strings.Builder
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' || b == '_' || b == '.' || b == '~':
			buf.WriteByte(b)
		case b == '/' && !encodeSlash:
			buf.WriteByte(b)
		default:
			fmt.Fprintf(&buf, "%%%02X", b)
		}
	}
	return buf.String()
}

func (c *S3Client) signRequest(req *http.Request, payloadHash string) {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	if req.URL.Host == "" {
		req.URL.Host = req.Host
	}
	req.Header.Set("host", req.URL.Host)

	headerKeys := make([]string, 0, len(req.Header))
	for k := range req.Header {
		headerKeys = append(headerKeys, strings.ToLower(k))
	}
	sort.Strings(headerKeys)

	var canonicalHeaders strings.Builder
	var signedHeaders strings.Builder
	for i, k := range headerKeys {
		canonicalHeaders.WriteString(k + ":" + strings.TrimSpace(req.Header.Get(k)) + "\n")
		signedHeaders.WriteString(k)
		if i < len(headerKeys)-1 {
			signedHeaders.WriteString(";")
		}
	}

	canonicalURI := uriEncode(req.URL.Path, false)
	if canonicalURI == "" {
		canonicalURI = "/"
	}

	query := req.URL.Query()
	queryKeys := make([]string, 0, len(query))
	for k := range query {
		queryKeys = append(queryKeys, k)
	}
	sort.Strings(queryKeys)

	var canonicalQuery strings.Builder
	for i, k := range queryKeys {
		canonicalQuery.WriteString(uriEncode(k, true) + "=" + uriEncode(query.Get(k), true))
		if i < len(queryKeys)-1 {
			canonicalQuery.WriteString("&")
		}
	}

	canonicalRequest := req.Method + "\n" + canonicalURI + "\n" + canonicalQuery.String() + "\n" + canonicalHeaders.String() + "\n" + signedHeaders.String() + "\n" + payloadHash
	credentialScope := dateStamp + "/" + c.config.Region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + credentialScope + "\n" + hashSHA256([]byte(canonicalRequest))

	signingKey := c.getSignatureKey(dateStamp)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	authHeader := "AWS4-HMAC-SHA256 Credential=" + c.config.AccessKey + "/" + credentialScope + ", SignedHeaders=" + signedHeaders.String() + ", Signature=" + signature
	req.Header.Set("Authorization", authHeader)
}

func (c *S3Client) presign(method, key string, expires time.Duration, payloadHash string) (string, error) {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	endpointURL, err := url.Parse(c.config.Endpoint)
	if err != nil {
		return "", err
	}

	cleanKey := strings.TrimLeft(key, "/")
	fullPath := "/" + c.config.Bucket + "/" + cleanKey
	canonicalURI := uriEncode(fullPath, false)
	credentialScope := dateStamp + "/" + c.config.Region + "/s3/aws4_request"

	q := url.Values{}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", c.config.AccessKey+"/"+credentialScope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.Itoa(int(expires.Seconds())))
	q.Set("X-Amz-SignedHeaders", "host")

	queryKeys := make([]string, 0, len(q))
	for k := range q {
		queryKeys = append(queryKeys, k)
	}
	sort.Strings(queryKeys)

	var canonicalQuery strings.Builder
	for i, k := range queryKeys {
		canonicalQuery.WriteString(uriEncode(k, true) + "=" + uriEncode(q.Get(k), true))
		if i < len(queryKeys)-1 {
			canonicalQuery.WriteString("&")
		}
	}

	host := endpointURL.Host
	canonicalHeaders := "host:" + host + "\n"
	signedHeaders := "host"

	canonicalRequest := method + "\n" + canonicalURI + "\n" + canonicalQuery.String() + "\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHash
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + credentialScope + "\n" + hashSHA256([]byte(canonicalRequest))

	signingKey := c.getSignatureKey(dateStamp)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	u := *endpointURL
	u.Path = fullPath
	u.RawQuery = canonicalQuery.String() + "&X-Amz-Signature=" + signature

	return u.String(), nil
}

func (c *S3Client) EnsureBucket(ctx context.Context) error {
	u, err := url.Parse(c.config.Endpoint)
	if err != nil {
		return err
	}
	u.Path = "/" + c.config.Bucket

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.String(), nil)
	if err != nil {
		return err
	}
	req.Host = u.Host
	c.signRequest(req, hashSHA256([]byte("")))

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}

	if resp.StatusCode == http.StatusOK {
		return nil
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodPut, u.String(), nil)
	if err != nil {
		return err
	}
	req.Host = u.Host
	c.signRequest(req, hashSHA256([]byte("")))

	resp, err = c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusConflict {
		return nil
	}

	body, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("EnsureBucket failed: %d %s", resp.StatusCode, string(body))
}

func (c *S3Client) PresignPut(key string, expires time.Duration) (string, error) {
	return c.presign(http.MethodPut, key, expires, "UNSIGNED-PAYLOAD")
}

func (c *S3Client) PresignGet(key string, expires time.Duration) (string, error) {
	return c.presign(http.MethodGet, key, expires, "UNSIGNED-PAYLOAD")
}

func (c *S3Client) PutObject(ctx context.Context, key, contentType string, body io.Reader, size int64) error {
	u, err := url.Parse(c.config.Endpoint)
	if err != nil {
		return err
	}
	u.Path = path.Join("/", c.config.Bucket, key)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), body)
	if err != nil {
		return err
	}
	req.Host = u.Host
	req.ContentLength = size
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	c.signRequest(req, "UNSIGNED-PAYLOAD")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("PutObject failed: %d %s", resp.StatusCode, string(b))
	}
	return nil
}

func (c *S3Client) GetObject(ctx context.Context, key string) (io.ReadCloser, error) {
	u, err := url.Parse(c.config.Endpoint)
	if err != nil {
		return nil, err
	}
	u.Path = path.Join("/", c.config.Bucket, key)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Host = u.Host

	c.signRequest(req, hashSHA256([]byte("")))

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("GetObject failed: %d %s", resp.StatusCode, string(b))
	}

	return resp.Body, nil
}

func (c *S3Client) VerifyObjectSHA256(ctx context.Context, key string) (string, int64, error) {
	rc, err := c.GetObject(ctx, key)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = rc.Close() }()

	h := sha256.New()
	size, err := io.Copy(h, rc)
	if err != nil {
		return "", 0, err
	}

	return hex.EncodeToString(h.Sum(nil)), size, nil
}

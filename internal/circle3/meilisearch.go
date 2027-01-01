package circle3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform"
)

type MeiliConfig struct {
	BaseURL string
	APIKey  string
	Index   string
}

type TermDoc struct {
	ID     string `json:"id"`
	Tenant string `json:"tenant"`
	Term   string `json:"term"`
	Weight int    `json:"weight"`
}

type MeiliClient struct {
	config MeiliConfig
	http   *http.Client
}

func NewMeiliClient(cfg MeiliConfig) *MeiliClient {
	return &MeiliClient{
		config: cfg,
		http:   &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *MeiliClient) doReq(ctx context.Context, method, reqPath string, body any) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.config.BaseURL+reqPath, reqBody)
	if err != nil {
		return nil, err
	}
	if c.config.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.config.APIKey)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return c.http.Do(req)
}

type taskResp struct {
	TaskUID int    `json:"taskUid"`
	Status  string `json:"status"`
}

func (c *MeiliClient) awaitTask(ctx context.Context, taskUID int) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}

		resp, err := c.doReq(ctx, http.MethodGet, fmt.Sprintf("/tasks/%d", taskUID), nil)
		if err != nil {
			return err
		}

		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			return fmt.Errorf("task check failed: %d %s", resp.StatusCode, string(b))
		}

		var t taskResp
		decErr := json.NewDecoder(resp.Body).Decode(&t)
		_ = resp.Body.Close()
		if decErr != nil {
			return decErr
		}

		if t.Status == "succeeded" {
			return nil
		}
		if t.Status == "failed" || t.Status == "canceled" {
			return fmt.Errorf("task %d ended with status %s", taskUID, t.Status)
		}
	}
}

func (c *MeiliClient) ConfigureIndex(ctx context.Context) error {
	// Check if index already exists before creating.
	getResp, err := c.doReq(ctx, http.MethodGet, "/indexes/"+c.config.Index, nil)
	if err != nil {
		return err
	}
	_ = getResp.Body.Close()

	if getResp.StatusCode == http.StatusNotFound {
		resp, createErr := c.doReq(ctx, http.MethodPost, "/indexes", map[string]string{
			"uid":        c.config.Index,
			"primaryKey": "id",
		})
		if createErr != nil {
			return createErr
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusConflict {
			b, _ := io.ReadAll(resp.Body)
			if !strings.Contains(string(b), "index_already_exists") {
				return fmt.Errorf("create index failed: %d %s", resp.StatusCode, string(b))
			}
		} else if resp.StatusCode == http.StatusAccepted {
			var t taskResp
			if decErr := json.NewDecoder(resp.Body).Decode(&t); decErr == nil {
				if waitErr := c.awaitTask(ctx, t.TaskUID); waitErr != nil {
					return waitErr
				}
			}
		}
	}

	// Set filterable attributes
	respF, err := c.doReq(ctx, http.MethodPut, "/indexes/"+c.config.Index+"/settings/filterable-attributes", []string{"tenant"})
	if err != nil {
		return err
	}
	defer func() { _ = respF.Body.Close() }()
	if respF.StatusCode == http.StatusAccepted {
		var t taskResp
		if decErr := json.NewDecoder(respF.Body).Decode(&t); decErr == nil {
			if awaitErr := c.awaitTask(ctx, t.TaskUID); awaitErr != nil {
				return awaitErr
			}
		}
	}

	// Set sortable attributes
	respS, err := c.doReq(ctx, http.MethodPut, "/indexes/"+c.config.Index+"/settings/sortable-attributes", []string{"weight"})
	if err != nil {
		return err
	}
	defer func() { _ = respS.Body.Close() }()
	if respS.StatusCode == http.StatusAccepted {
		var t taskResp
		if err := json.NewDecoder(respS.Body).Decode(&t); err == nil {
			if awaitErr := c.awaitTask(ctx, t.TaskUID); awaitErr != nil {
				return awaitErr
			}
		}
	}

	return nil
}

func (c *MeiliClient) UpsertDocument(ctx context.Context, doc TermDoc) error {
	resp, err := c.doReq(ctx, http.MethodPost, "/indexes/"+c.config.Index+"/documents", []TermDoc{doc})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusAccepted {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upsert failed: %d %s", resp.StatusCode, string(b))
	}

	var t taskResp
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return err
	}

	return c.awaitTask(ctx, t.TaskUID)
}

func (c *MeiliClient) Suggest(ctx context.Context, tenant, query string, limit int) ([]TermDoc, error) {
	if strings.ContainsAny(tenant, "\"\n\r\t\\") {
		return nil, errors.New("invalid tenant string")
	}

	reqBody := map[string]any{
		"q":      query,
		"limit":  limit,
		"filter": fmt.Sprintf("tenant = %q", tenant),
	}

	resp, err := c.doReq(ctx, http.MethodPost, "/indexes/"+c.config.Index+"/search", reqBody)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("search failed: %d %s", resp.StatusCode, string(b))
	}

	var res struct {
		Hits []TermDoc `json:"hits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}

	return res.Hits, nil
}

type meiliSink struct {
	client *MeiliClient
}

func (s *meiliSink) Send(ctx context.Context, out platform.Outbound, _ platform.Delivery) error {
	var doc TermDoc
	if err := json.Unmarshal(out.Body, &doc); err != nil {
		return err
	}
	doc.Tenant = out.Tenant
	return s.client.UpsertDocument(ctx, doc)
}

func (c *MeiliClient) Sink() platform.Sink {
	return &meiliSink{client: c}
}

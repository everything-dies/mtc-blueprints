// Package circle2 provides multi-agent swarm primitives.
package circle2

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"

	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"

	rag "github.com/everything-dies/mtc-rag"
	realtime "github.com/everything-dies/mtc-realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrBoardBudgetExhausted = errors.New("agent board post budget exhausted")
	ErrBarrierIncomplete    = errors.New("fanout barrier has incomplete items")
	ErrEmptyTenant          = errors.New("tenant is required")
)

type BoardPost struct {
	ID           string
	BoardID      string
	Seq          int
	AgentID      string
	OwnerID      string
	Kind         string
	Body         string
	Consolidated bool
}

type MemoryDraft struct {
	ID      string
	Title   string
	Content string
}

type MemoryHit struct {
	ID       string
	Title    string
	Content  string
	Distance float32
}

type QueryProfile struct {
	Profile rag.QueryProfile
}

type FanoutStatus string

const (
	FanoutStatusRunning   FanoutStatus = "running"
	FanoutStatusCompleted FanoutStatus = "completed"
)

type LocalityHints struct {
	PromptCacheKey string
	AgentRole      string
	WorkflowID     string
	PrefixHash     string
}

func ComputeLocalityHints(secret []byte, tenant, workflowID, agentRole, frozenPrefix string) (LocalityHints, error) {
	if len(secret) == 0 || tenant == "" || workflowID == "" || agentRole == "" {
		return LocalityHints{}, errors.New("empty secret, tenant, workflowID, or agentRole")
	}

	hash := sha256.Sum256([]byte(frozenPrefix))
	prefixHash := hex.EncodeToString(hash[:])

	mac := hmac.New(sha256.New, secret)

	writeLengthPrefixed := func(s string) {
		_ = binary.Write(mac, binary.BigEndian, int64(len(s)))
		mac.Write([]byte(s))
	}

	writeLengthPrefixed(tenant)
	writeLengthPrefixed(agentRole)
	writeLengthPrefixed(prefixHash)

	return LocalityHints{
		PromptCacheKey: hex.EncodeToString(mac.Sum(nil)),
		AgentRole:      agentRole,
		WorkflowID:     workflowID,
		PrefixHash:     prefixHash,
	}, nil
}

func ApplyLocalityHeaders(h http.Header, hints LocalityHints) {
	h.Set("X-Mtc-Locality-Key", hints.PromptCacheKey)
	h.Set("X-Mtc-Agent-Role", hints.AgentRole)
	h.Set("X-Mtc-Workflow-Id", hints.WorkflowID)
	h.Set("X-Mtc-Prefix-Hash", hints.PrefixHash)
}

func RenderBoardContext(frozenCharter string, posts []BoardPost) (string, string) {
	var sb strings.Builder
	sb.WriteString(frozenCharter)

	sorted := make([]BoardPost, len(posts))
	copy(sorted, posts)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Seq < sorted[j].Seq
	})

	for _, p := range sorted {
		fmt.Fprintf(&sb, "\n---\nSeq: %d\nAgent: %s\nKind: %s\n\n%s\n", p.Seq, p.AgentID, p.Kind, p.Body)
	}

	ctxStr := sb.String()
	hash := sha256.Sum256([]byte(frozenCharter))
	prefixHash := hex.EncodeToString(hash[:])

	return ctxStr, prefixHash
}

func withTenantTx(ctx context.Context, pool *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	if tenant == "" {
		return ErrEmptyTenant
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant', $1, true)", tenant); err != nil {
		return err
	}

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

type SwarmBoard struct {
	pool *pgxpool.Pool
	bus  realtime.EventBus
}

func NewSwarmBoard(pool *pgxpool.Pool, bus realtime.EventBus) *SwarmBoard {
	return &SwarmBoard{
		pool: pool,
		bus:  bus,
	}
}

func (s *SwarmBoard) CreateBoard(ctx context.Context, tenant, boardID, topic string, maxPosts int) error {
	return withTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO public.agent_boards (id, topic, max_posts)
			VALUES ($1, $2, $3)
		`, boardID, topic, maxPosts)
		return err
	})
}

func (s *SwarmBoard) Post(ctx context.Context, tenant, boardID, agentID, ownerID, kind, body string) (BoardPost, error) {
	var post BoardPost
	err := withTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		var maxPosts, postCount int
		err := tx.QueryRow(ctx, `
			SELECT max_posts, post_count
			FROM public.agent_boards
			WHERE id = $1
			FOR UPDATE
		`, boardID).Scan(&maxPosts, &postCount)
		if err != nil {
			return err
		}

		if postCount >= maxPosts {
			return ErrBoardBudgetExhausted
		}

		newPostCount := postCount + 1
		_, err = tx.Exec(ctx, `
			UPDATE public.agent_boards
			SET post_count = $1, version = version + 1
			WHERE id = $2
		`, newPostCount, boardID)
		if err != nil {
			return err
		}

		postID := uuid.New().String()
		err = tx.QueryRow(ctx, `
			INSERT INTO public.agent_board_posts (id, board_id, seq, agent_id, owner_id, kind, body)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, board_id, seq, agent_id, owner_id, kind, body, consolidated
		`, postID, boardID, newPostCount, agentID, ownerID, kind, body).Scan(
			&post.ID, &post.BoardID, &post.Seq, &post.AgentID, &post.OwnerID, &post.Kind, &post.Body, &post.Consolidated,
		)
		return err
	})
	if err != nil {
		return BoardPost{}, err
	}

	if s.bus != nil {
		evt, _ := json.Marshal(post)
		_ = s.bus.PublishEvent(ctx, realtime.Event{
			ID:     uuid.New().String(),
			Topic:  "board:" + boardID,
			Tenant: tenant,
			Type:   "board_post",
			Data:   evt,
		})
	}

	return post, nil
}

func (s *SwarmBoard) ConsolidateBoard(ctx context.Context, tenant, boardID string, embedder rag.Embedder, synthesize func([]BoardPost) []MemoryDraft) (int, error) {
	var count int
	err := withTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, board_id, seq, agent_id, owner_id, kind, body, consolidated
			FROM public.agent_board_posts
			WHERE board_id = $1 AND NOT consolidated
			ORDER BY seq
			FOR UPDATE
		`, boardID)
		if err != nil {
			return err
		}
		defer rows.Close()

		var posts []BoardPost
		for rows.Next() {
			var p BoardPost
			if errScan := rows.Scan(&p.ID, &p.BoardID, &p.Seq, &p.AgentID, &p.OwnerID, &p.Kind, &p.Body, &p.Consolidated); errScan != nil {
				return errScan
			}
			posts = append(posts, p)
		}
		if errRows := rows.Err(); errRows != nil {
			return errRows
		}

		if len(posts) == 0 {
			return nil
		}

		drafts := synthesize(posts)
		if len(drafts) > 0 {
			var texts []string
			for _, d := range drafts {
				texts = append(texts, d.Title+" "+d.Content)
			}
			embeddings, errEmbed := embedder.Embed(ctx, texts)
			if errEmbed != nil {
				return errEmbed
			}

			for i, d := range drafts {
				id := d.ID
				if id == "" {
					id = uuid.New().String()
				}
				_, errEx := tx.Exec(ctx, `
					INSERT INTO public.agent_memory_chunks (id, board_id, title, content, embedding)
					VALUES ($1, $2, $3, $4, $5)
				`, id, boardID, d.Title, d.Content, embeddings[i])
				if errEx != nil {
					return errEx
				}
			}
		}

		var postIDs []string
		for _, p := range posts {
			postIDs = append(postIDs, p.ID)
		}

		_, errUpd := tx.Exec(ctx, `
			UPDATE public.agent_board_posts
			SET consolidated = true, version = version + 1
			WHERE id = ANY($1)
		`, postIDs)
		if errUpd != nil {
			return errUpd
		}

		count = len(posts)
		return nil
	})
	return count, err
}

func (s *SwarmBoard) RecallMemory(ctx context.Context, tenant, boardID, query string, embedder rag.Embedder, limit int) ([]MemoryHit, error) {
	var hits []MemoryHit
	err := withTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		embeddings, errEmbed := embedder.Embed(ctx, []string{query})
		if errEmbed != nil {
			return errEmbed
		}
		emb := embeddings[0]

		qProfile := rag.ClassifyQuery(query)

		rows, errQuery := tx.Query(ctx, `
			SELECT id, title, content, embedding,
			       ts_rank_cd(search_tsv, websearch_to_tsquery('simple', $2)) AS lexical_score
			FROM public.agent_memory_chunks
			WHERE board_id = $1
		`, boardID, query)
		if errQuery != nil {
			return errQuery
		}
		defer rows.Close()

		var lexicalResults []rag.Candidate
		var denseResults []rag.Candidate
		hitMap := make(map[string]MemoryHit)

		for rows.Next() {
			var h MemoryHit
			var rowEmb []float32
			var lexScore float32
			if errScan := rows.Scan(&h.ID, &h.Title, &h.Content, &rowEmb, &lexScore); errScan != nil {
				return errScan
			}
			hitMap[h.ID] = h
			if lexScore > 0 {
				lexicalResults = append(lexicalResults, rag.Candidate{ID: h.ID, Score: lexScore})
			}
			denseResults = append(denseResults, rag.Candidate{ID: h.ID, Score: cosineSimilarity(rowEmb, emb)})
		}
		if errRows := rows.Err(); errRows != nil {
			return errRows
		}

		sortCandidatesDesc := func(list []rag.Candidate) {
			sort.Slice(list, func(i, j int) bool {
				if list[i].Score != list[j].Score {
					return list[i].Score > list[j].Score
				}
				return list[i].ID < list[j].ID
			})
		}
		sortCandidatesDesc(lexicalResults)
		sortCandidatesDesc(denseResults)

		fused := rag.FuseRRFWeighted(60, [][]rag.Candidate{lexicalResults, denseResults}, []float32{qProfile.FTSWeight, qProfile.VectorWeight})
		for i, res := range fused {
			if limit > 0 && i >= limit {
				break
			}
			hit := hitMap[res.ID]
			hit.Distance = res.Score
			hits = append(hits, hit)
		}
		return nil
	})
	return hits, err
}

func cosineSimilarity(a, b []float32) float32 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		av := float64(a[i])
		bv := float64(b[i])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(normA) * math.Sqrt(normB)))
}

type FanoutBarrier struct {
	pool *pgxpool.Pool
}

func NewFanoutBarrier(pool *pgxpool.Pool) *FanoutBarrier {
	return &FanoutBarrier{pool: pool}
}

func (f *FanoutBarrier) OpenRun(ctx context.Context, tenant, runID string, itemKeys []string) error {
	if len(itemKeys) == 0 {
		return errors.New("itemKeys cannot be empty")
	}

	keys := make([]string, 0, len(itemKeys))
	seen := make(map[string]bool)
	for _, k := range itemKeys {
		if k == "" {
			return errors.New("empty item key")
		}
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}

	return withTenantTx(ctx, f.pool, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO public.fanout_runs (id, expected_count)
			VALUES ($1, $2)
		`, runID, len(keys))
		if err != nil {
			return err
		}

		for _, k := range keys {
			id := uuid.New().String()
			_, errEx := tx.Exec(ctx, `
				INSERT INTO public.fanout_items (id, run_id, item_key)
				VALUES ($1, $2, $3)
			`, id, runID, k)
			if errEx != nil {
				return errEx
			}
		}
		return nil
	})
}

func (f *FanoutBarrier) CompleteItem(ctx context.Context, tenant, runID, itemKey, workerAgentID, resultJSON string) (FanoutStatus, error) {
	var status FanoutStatus
	err := withTenantTx(ctx, f.pool, tenant, func(tx pgx.Tx) error {
		var expected, completed int
		var currentStatus string
		err := tx.QueryRow(ctx, `
			SELECT expected_count, completed_count, status
			FROM public.fanout_runs
			WHERE id = $1
			FOR UPDATE
		`, runID).Scan(&expected, &completed, &currentStatus)
		if err != nil {
			return err
		}

		res, errUpd := tx.Exec(ctx, `
			UPDATE public.fanout_items
			SET status = 'completed', worker_agent_id = $3, result_json = $4, version = version + 1
			WHERE run_id = $1 AND item_key = $2 AND status = 'pending'
		`, runID, itemKey, workerAgentID, resultJSON)
		if errUpd != nil {
			return errUpd
		}

		if res.RowsAffected() == 1 {
			completed++
			if completed >= expected {
				currentStatus = string(FanoutStatusCompleted)
			} else {
				currentStatus = string(FanoutStatusRunning)
			}

			_, errUpd2 := tx.Exec(ctx, `
				UPDATE public.fanout_runs
				SET completed_count = $1, status = $2, version = version + 1
				WHERE id = $3
			`, completed, currentStatus, runID)
			if errUpd2 != nil {
				return errUpd2
			}
		}
		status = FanoutStatus(currentStatus)
		return nil
	})
	return status, err
}

func (f *FanoutBarrier) Finalize(ctx context.Context, tenant, runID string) (FanoutStatus, error) {
	var status string
	var expected, completed int
	err := withTenantTx(ctx, f.pool, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT expected_count, completed_count, status
			FROM public.fanout_runs
			WHERE id = $1
		`, runID).Scan(&expected, &completed, &status)
	})
	if err != nil {
		return "", err
	}

	if completed < expected || status != string(FanoutStatusCompleted) {
		return "", ErrBarrierIncomplete
	}

	return FanoutStatus(status), nil
}

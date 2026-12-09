package elasticsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	es8 "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
)

const (
	DefaultEpisodicIndex = "yuki_episodic_v1"
	DefaultSummaryIndex  = "yuki_summary_chunks_v1"
	DefaultContextIndex  = "yuki_context_items_v1"
	LegacyArchiveIndex   = "yuki_archive_v1"
)

// Config configures the official go-elasticsearch/v8 adapter.
type Config struct {
	Addresses     []string
	Username      string
	Password      string
	EpisodicIndex string
	SummaryIndex  string
	ContextIndex  string
	EmbeddingDims int
}

// Client implements episodic.SearchIndex, summary.SearchIndex, and indexer.BulkWriter
// backed by github.com/elastic/go-elasticsearch/v8 with mandatory routing=user_id.
type Client struct {
	es            *es8.Client
	episodicIndex string
	summaryIndex  string
	contextIndex  string
	embeddingDims int
}

// NewClient creates an Elasticsearch v8 client.
func NewClient(cfg Config) (*Client, error) {
	addrs := cfg.Addresses
	if len(addrs) == 0 {
		addrs = []string{"http://localhost:9200"}
	}
	epIdx := strings.TrimSpace(cfg.EpisodicIndex)
	if epIdx == "" {
		epIdx = DefaultEpisodicIndex
	}
	sumIdx := strings.TrimSpace(cfg.SummaryIndex)
	if sumIdx == "" {
		sumIdx = DefaultSummaryIndex
	}
	ctxIdx := strings.TrimSpace(cfg.ContextIndex)
	if ctxIdx == "" {
		ctxIdx = DefaultContextIndex
	}
	dims := cfg.EmbeddingDims
	if dims <= 0 {
		dims = 512
	}

	esCfg := es8.Config{
		Addresses: addrs,
		Username:  cfg.Username,
		Password:  cfg.Password,
	}
	es, err := es8.NewClient(esCfg)
	if err != nil {
		return nil, fmt.Errorf("create elasticsearch client: %w", err)
	}
	return &Client{
		es:            es,
		episodicIndex: epIdx,
		summaryIndex:  sumIdx,
		contextIndex:  ctxIdx,
		embeddingDims: dims,
	}, nil
}

// Ping verifies Elasticsearch cluster reachability.
func (c *Client) Ping(ctx context.Context) error {
	res, err := c.es.Ping(c.es.Ping.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("elasticsearch ping: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		return fmt.Errorf("elasticsearch ping status %s", res.Status())
	}
	return nil
}

// DeleteIndex removes an index; a missing index is treated as already deleted.
func (c *Client) DeleteIndex(ctx context.Context, name string) error {
	res, err := c.es.Indices.Delete([]string{name}, c.es.Indices.Delete.WithContext(ctx), c.es.Indices.Delete.WithIgnoreUnavailable(true))
	if err != nil {
		return fmt.Errorf("es delete index %s: %w", name, err)
	}
	defer res.Body.Close()
	if res.IsError() && res.StatusCode != http.StatusNotFound {
		return fmt.Errorf("es delete index %s status %s", name, res.Status())
	}
	return nil
}

// EnsureIndices creates the episodic, summary chunk, and context item indices.
func (c *Client) EnsureIndices(ctx context.Context) error {
	if err := c.ensureIndex(ctx, c.episodicIndex, episodicMappingJSON(c.embeddingDims)); err != nil {
		return err
	}
	if err := c.ensureIndex(ctx, c.summaryIndex, summaryMappingJSON(c.embeddingDims)); err != nil {
		return err
	}
	return c.ensureIndex(ctx, c.contextIndex, contextMappingJSON())
}

func (c *Client) ensureIndex(ctx context.Context, name, body string) error {
	existsRes, err := c.es.Indices.Exists([]string{name}, c.es.Indices.Exists.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("es index exists %s: %w", name, err)
	}
	existsRes.Body.Close()
	if existsRes.StatusCode == 200 {
		return c.ensureDeletionMapping(ctx, name)
	}

	res, err := c.es.Indices.Create(name,
		c.es.Indices.Create.WithContext(ctx),
		c.es.Indices.Create.WithBody(strings.NewReader(body)),
	)
	if err != nil {
		return fmt.Errorf("es create index %s: %w", name, err)
	}
	defer res.Body.Close()
	if res.IsError() {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		if res.StatusCode == 400 && bytes.Contains(b, []byte("resource_already_exists_exception")) {
			return c.ensureDeletionMapping(ctx, name)
		}
		return fmt.Errorf("es create index %s status %s: %s", name, res.Status(), strings.TrimSpace(string(b)))
	}
	return nil
}

func (c *Client) ensureDeletionMapping(ctx context.Context, name string) error {
	res, err := c.es.Indices.PutMapping([]string{name}, strings.NewReader(`{"properties":{"is_deleted":{"type":"boolean"}}}`),
		c.es.Indices.PutMapping.WithContext(ctx),
	)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.IsError() {
		return fmt.Errorf("es update deletion mapping %s: %s", name, res.Status())
	}
	return nil
}

// BulkApply updates searchable documents and applies durable tombstones, with routing by user ID.
func (c *Client) BulkApply(ctx context.Context, ops []indexer.BulkOp) ([]indexer.FailedOp, error) {
	if len(ops) == 0 {
		return nil, nil
	}

	var (
		buf     bytes.Buffer
		bulkOps []indexer.BulkOp
		deletes []deleteOp
	)

	for _, op := range ops {
		ev := op.Event
		routing := ev.UserID.String()

		switch ev.EventType {
		case search.EventEpisodicUpsert:
			meta := map[string]any{
				"update": map[string]any{
					"_index": c.episodicIndex, "_id": ev.ID.String(), "retry_on_conflict": 3, "routing": routing,
				},
			}
			doc := map[string]any{
				"id": ev.ID.String(), "user_id": ev.UserID.String(), "assistant_id": ev.AssistantID.String(),
				"scope": ev.Scope, "content": ev.Content, "tags": ev.Tags, "is_active": ev.IsActive,
				"event_at": ev.EventAt, "valid_from": ev.ValidFrom, "valid_to": ev.ValidTo,
				"superseded_by": uuidPtrString(ev.SupersededBy), "source_seq_start": ev.SeqStart,
				"source_seq_end": ev.SeqEnd, "created_at": ev.CreatedAt, "updated_at": ev.UpdatedAt,
			}
			if len(op.Embedding) > 0 {
				doc["embedding"] = op.Embedding
			}
			writeNDJSONLine(&buf, meta)
			writeNDJSONLine(&buf, map[string]any{"doc": doc, "doc_as_upsert": true})
			bulkOps = append(bulkOps, op)

		case search.EventEpisodicPatchState:
			meta := map[string]any{
				"update": map[string]any{
					"_index": c.episodicIndex, "_id": ev.ID.String(), "retry_on_conflict": 3, "routing": routing,
				},
			}
			patch := map[string]any{
				"doc": map[string]any{
					"is_active": ev.IsActive, "valid_to": ev.ValidTo,
					"superseded_by": uuidPtrString(ev.SupersededBy), "updated_at": ev.UpdatedAt,
				},
				"doc_as_upsert": false,
			}
			writeNDJSONLine(&buf, meta)
			writeNDJSONLine(&buf, patch)
			bulkOps = append(bulkOps, op)

		case search.EventEpisodicDelete:
			writeNDJSONLine(&buf, map[string]any{"update": map[string]any{
				"_index": c.episodicIndex, "_id": ev.ID.String(), "routing": routing, "retry_on_conflict": 3,
			}})
			writeNDJSONLine(&buf, map[string]any{
				"doc": map[string]any{"is_deleted": true, "user_id": routing}, "doc_as_upsert": true,
			})
			bulkOps = append(bulkOps, op)

		case search.EventSummaryChunkUpsert:
			meta := map[string]any{
				"update": map[string]any{
					"_index": c.summaryIndex, "_id": ev.ID.String(), "retry_on_conflict": 3, "routing": routing,
				},
			}
			doc := map[string]any{
				"id": ev.ID.String(), "user_id": ev.UserID.String(), "assistant_id": ev.AssistantID.String(),
				"summary_id": uuidPtrString(ev.SummaryID), "epoch": ev.Epoch, "chunk_index": ev.ChunkIndex,
				"heading_path": ev.HeadingPath, "content": ev.Content, "lang": ev.Lang,
				"time_from": ev.TimeFrom, "time_to": ev.TimeTo, "created_at": ev.CreatedAt, "is_deleted": false,
			}
			if len(op.Embedding) > 0 {
				doc["embedding"] = op.Embedding
			}
			writeNDJSONLine(&buf, meta)
			writeNDJSONLine(&buf, map[string]any{"doc": doc, "doc_as_upsert": true})
			bulkOps = append(bulkOps, op)

		case search.EventContextChunkUpsert:
			docID := fmt.Sprintf("%d:%d", ev.ItemID, ev.ChunkIndex)
			meta := map[string]any{
				"update": map[string]any{
					"_index": c.contextIndex, "_id": docID, "retry_on_conflict": 3, "routing": routing,
				},
			}
			doc := map[string]any{
				"id": docID, "item_id": fmt.Sprintf("%d", ev.ItemID), "item_type": ev.ItemType,
				"user_id": ev.UserID.String(), "assistant_id": ev.AssistantID.String(),
				"epoch": ev.Epoch, "step_no": ev.StepNo, "chunk_index": ev.ChunkIndex,
				"chunk_text": ev.Content, "token_count": ev.TokenCount, "created_at": ev.CreatedAt, "is_deleted": false,
			}
			writeNDJSONLine(&buf, meta)
			writeNDJSONLine(&buf, map[string]any{"doc": doc, "doc_as_upsert": true})
			bulkOps = append(bulkOps, op)

		case search.EventSummaryDelete, search.EventContextDelete:
			deletes = append(deletes, deleteOp{ev: ev})
		}
	}

	var failed []indexer.FailedOp

	if len(bulkOps) > 0 {
		res, err := c.es.Bulk(bytes.NewReader(buf.Bytes()), c.es.Bulk.WithContext(ctx))
		if err != nil {
			return nil, fmt.Errorf("es bulk request: %w", err)
		}
		defer res.Body.Close()

		raw, err := io.ReadAll(io.LimitReader(res.Body, 16*1024*1024))
		if err != nil {
			return nil, fmt.Errorf("read es bulk response: %w", err)
		}
		if res.IsError() {
			return nil, fmt.Errorf("es bulk status %s: %s", res.Status(), strings.TrimSpace(string(raw)))
		}

		var parsed struct {
			Errors bool                       "json:\"errors\""
			Items  []map[string]bulkItemReply "json:\"items\""
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("decode es bulk response: %w", err)
		}
		if len(parsed.Items) != len(bulkOps) {
			return nil, fmt.Errorf("es bulk returned %d results for %d operations", len(parsed.Items), len(bulkOps))
		}
		if parsed.Errors {
			for i, itemMap := range parsed.Items {
				for _, reply := range itemMap {
					if retryableIndexStatus(reply.Status) {
						return nil, fmt.Errorf("retryable es bulk item status %d", reply.Status)
					}
					if reply.Status >= 400 {
						errMsg := fmt.Sprintf("status %d", reply.Status)
						if reply.Error != nil && reply.Error.Reason != "" {
							errMsg = fmt.Sprintf("status %d: %s", reply.Status, reply.Error.Reason)
						}
						failed = append(failed, indexer.FailedOp{Event: bulkOps[i].Event, Error: errMsg})
					}
				}
			}
		}
	}

	for _, del := range deletes {
		ev := del.ev
		index := c.summaryIndex
		filters := []map[string]any{
			{"term": map[string]any{"user_id": ev.UserID.String()}},
			{"term": map[string]any{"assistant_id": ev.AssistantID.String()}},
		}
		if ev.EventType == search.EventContextDelete {
			index = c.contextIndex
			if ev.Epoch > 0 {
				filters = append(filters, map[string]any{"term": map[string]any{"epoch": ev.Epoch}})
			}
			if ev.ItemID > 0 {
				filters = append(filters, map[string]any{"term": map[string]any{"item_id": fmt.Sprintf("%d", ev.ItemID)}})
			}
		} else if ev.SummaryID != nil {
			filters = append(filters, map[string]any{"term": map[string]any{"summary_id": ev.SummaryID.String()}})
		}
		qBody, _ := json.Marshal(map[string]any{
			"script": map[string]any{"source": "ctx._source.is_deleted = true"},
			"query":  map[string]any{"bool": map[string]any{"filter": filters}},
		})
		res, err := c.es.UpdateByQuery(
			[]string{index},
			c.es.UpdateByQuery.WithBody(bytes.NewReader(qBody)),
			c.es.UpdateByQuery.WithContext(ctx),
			c.es.UpdateByQuery.WithRouting(ev.UserID.String()),
		)
		if err != nil {
			return nil, fmt.Errorf("es update_by_query: %w", err)
		}
		res.Body.Close()
		if retryableIndexStatus(res.StatusCode) {
			return nil, fmt.Errorf("retryable es update_by_query status %s", res.Status())
		}
		if res.IsError() && res.StatusCode != 404 {
			failed = append(failed, indexer.FailedOp{Event: ev, Error: "update_by_query status " + res.Status()})
		}
	}

	return failed, nil
}

type deleteOp struct {
	ev search.OutboxEvent
}

func retryableIndexStatus(status int) bool {
	return status == http.StatusConflict || status == http.StatusTooManyRequests || status >= 500
}

type bulkItemReply struct {
	Status int `json:"status"`
	Error  *struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	} `json:"error,omitempty"`
}

// SearchEpisodic runs dual-signal retrieval (BM25 multi_match + 512d kNN) on yuki_episodic_v1
// strictly routed to the user's shard via routing=user_id.
func (c *Client) SearchEpisodic(ctx context.Context, q episodic.SearchQuery) ([]search.RankedHit, []search.RankedHit, error) {
	limit := q.CandidateLimit
	if limit <= 0 {
		limit = 40
	}

	filters := []map[string]any{
		{"term": map[string]any{"user_id": q.UserID.String()}},
		{"bool": map[string]any{"must_not": map[string]any{"term": map[string]any{"is_deleted": true}}}},
	}
	if !q.IncludeHistorical {
		filters = append(filters, map[string]any{"term": map[string]any{"is_active": true}})
	}
	switch q.Scope {
	case episodic.ScopeAssistant:
		filters = append(filters,
			map[string]any{"term": map[string]any{"scope": episodic.ScopeAssistant}},
			map[string]any{"term": map[string]any{"assistant_id": q.AssistantID.String()}},
		)
	case episodic.ScopeGlobalPersonal:
		filters = append(filters, map[string]any{"term": map[string]any{"scope": episodic.ScopeGlobalPersonal}})
	default:
		// Same user's assistant memories OR same user's global_personal memories.
		filters = append(filters, map[string]any{
			"bool": map[string]any{
				"should": []map[string]any{
					{
						"bool": map[string]any{
							"filter": []map[string]any{
								{"term": map[string]any{"scope": episodic.ScopeAssistant}},
								{"term": map[string]any{"assistant_id": q.AssistantID.String()}},
							},
						},
					},
					{"term": map[string]any{"scope": episodic.ScopeGlobalPersonal}},
				},
				"minimum_should_match": 1,
			},
		})
	}
	if q.TimeFrom != nil || q.TimeTo != nil {
		rng := map[string]any{}
		if q.TimeFrom != nil {
			rng["gte"] = q.TimeFrom.UTC().Format("2006-01-02T15:04:05Z")
		}
		if q.TimeTo != nil {
			rng["lte"] = q.TimeTo.UTC().Format("2006-01-02T15:04:05Z")
		}
		filters = append(filters, map[string]any{"range": map[string]any{"valid_from": rng}})
	}

	// 1. BM25 branch (tags boosted 2x, code subfield 1.2x, content 1x — NEVER hard tag filter!).
	bm25Body := map[string]any{
		"size":    limit,
		"_source": false,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
				"must": []map[string]any{
					{
						"multi_match": map[string]any{
							"query":  q.QueryText,
							"fields": []string{"tags^2.0", "content.code^1.2", "content^1.0"},
							"type":   "best_fields",
						},
					},
				},
			},
		},
	}
	bm25Hits, err := c.runSearchIDs(ctx, c.episodicIndex, q.UserID.String(), bm25Body)
	if err != nil {
		return nil, nil, err
	}

	// 2. Dense kNN branch (pre-filtered by same user_id & active filters).
	var vecHits []search.RankedHit
	if len(q.QueryVector) > 0 {
		knnBody := map[string]any{
			"size":    limit,
			"_source": false,
			"knn": map[string]any{
				"field":          "embedding",
				"query_vector":   q.QueryVector,
				"k":              limit,
				"num_candidates": max(100, limit*3),
				"filter":         filters,
			},
		}
		vecHits, err = c.runSearchIDs(ctx, c.episodicIndex, q.UserID.String(), knnBody)
		if err != nil {
			return nil, nil, err
		}
	}

	return bm25Hits, vecHits, nil
}

func (c *Client) runSearchIDs(ctx context.Context, index, routing string, body map[string]any) ([]search.RankedHit, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req := esapi.SearchRequest{
		Index:   []string{index},
		Body:    bytes.NewReader(payload),
		Routing: []string{routing},
	}
	res, err := req.Do(ctx, c.es)
	if err != nil {
		return nil, fmt.Errorf("es search %s: %w", index, err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == 404 {
		return nil, nil
	}
	if res.IsError() {
		return nil, fmt.Errorf("es search %s status %s: %s", index, res.Status(), strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Hits struct {
			Hits []struct {
				ID    string  `json:"_id"`
				Score float64 `json:"_score"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode es search response: %w", err)
	}

	out := make([]search.RankedHit, 0, len(parsed.Hits.Hits))
	for i, h := range parsed.Hits.Hits {
		parsedID, err := uuid.Parse(h.ID)
		if err != nil {
			continue
		}
		out = append(out, search.RankedHit{
			ID:    parsedID,
			Score: h.Score,
			Rank:  i + 1,
		})
	}
	return out, nil
}

func writeNDJSONLine(buf *bytes.Buffer, v any) {
	b, _ := json.Marshal(v)
	buf.Write(b)
	buf.WriteByte('\n')
}

func uuidPtrString(u *uuid.UUID) any {
	if u == nil {
		return nil
	}
	return u.String()
}

func episodicMappingJSON(dims int) string {
	return fmt.Sprintf(`{
  "settings": {
    "number_of_shards": 6,
    "number_of_replicas": 0,
    "analysis": {
      "analyzer": {
        "yuki_index_analyzer": {"type": "custom", "tokenizer": "ik_max_word", "filter": ["lowercase"]},
        "yuki_search_analyzer": {"type": "custom", "tokenizer": "ik_smart", "filter": ["lowercase"]},
        "yuki_code_analyzer": {"type": "custom", "tokenizer": "standard", "filter": ["lowercase", "asciifolding"]}
      }
    }
  },
  "mappings": {
    "_routing": {"required": true},
    "dynamic": "strict",
    "properties": {
      "id": {"type": "keyword"},
      "is_deleted": {"type": "boolean"},
      "user_id": {"type": "keyword"},
      "assistant_id": {"type": "keyword"},
      "scope": {"type": "keyword"},
      "content": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer", "fields": {"code": {"type": "text", "analyzer": "yuki_code_analyzer"}}},
      "tags": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer", "fields": {"keyword": {"type": "keyword"}}},
      "is_active": {"type": "boolean"},
      "event_at": {"type": "date"},
      "valid_from": {"type": "date"},
      "valid_to": {"type": "date"},
      "superseded_by": {"type": "keyword"},
      "source_seq_start": {"type": "long"},
      "source_seq_end": {"type": "long"},
      "created_at": {"type": "date"},
      "updated_at": {"type": "date"},
      "embedding": {"type": "dense_vector", "dims": %d, "index": true, "similarity": "cosine", "index_options": {"type": "int8_hnsw", "m": 16, "ef_construction": 128}}
    }
  }
}`, dims)
}

// SearchSummaryChunks runs BM25 + kNN on summary chunks, routed by user_id.
func (c *Client) SearchSummaryChunks(ctx context.Context, q summary.SummarySearchQuery) ([]search.RankedHit, []search.RankedHit, error) {
	limit := q.CandidateLimit
	if limit <= 0 {
		limit = 40
	}
	filters := []map[string]any{
		{"term": map[string]any{"user_id": q.UserID.String()}},
		{"term": map[string]any{"assistant_id": q.AssistantID.String()}},
		{"bool": map[string]any{"must_not": map[string]any{"term": map[string]any{"is_deleted": true}}}},
	}
	if q.TimeFrom != nil {
		filters = append(filters, map[string]any{"range": map[string]any{"time_to": map[string]any{"gte": q.TimeFrom.UTC().Format(time.RFC3339)}}})
	}
	if q.TimeTo != nil {
		filters = append(filters, map[string]any{"range": map[string]any{"time_from": map[string]any{"lte": q.TimeTo.UTC().Format(time.RFC3339)}}})
	}
	bm25Body := map[string]any{
		"size": limit, "_source": false,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
				"must": []map[string]any{{"multi_match": map[string]any{
					"query": q.QueryText, "fields": []string{"content^1.0", "content.en^0.8", "heading_path^0.5"}, "type": "best_fields",
				}}},
			},
		},
	}
	bm25Hits, err := c.runSearchIDs(ctx, c.summaryIndex, q.UserID.String(), bm25Body)
	if err != nil {
		return nil, nil, err
	}
	var vecHits []search.RankedHit
	if len(q.QueryVector) > 0 {
		knnBody := map[string]any{
			"size": limit, "_source": false,
			"knn": map[string]any{
				"field": "embedding", "query_vector": q.QueryVector, "k": limit,
				"num_candidates": max(100, limit*3), "filter": filters,
			},
		}
		vecHits, err = c.runSearchIDs(ctx, c.summaryIndex, q.UserID.String(), knnBody)
		if err != nil {
			return nil, nil, err
		}
	}
	return bm25Hits, vecHits, nil
}

// SearchContextItems runs keyword/structured retrieval on detail chunks inside
// exactly one epoch. There is no embedding branch for L3 detail search.
func (c *Client) SearchContextItems(ctx context.Context, q summary.DetailSearchQuery) ([]summary.ContextHit, error) {
	limit := q.CandidateLimit
	if limit <= 0 {
		limit = 40
	}
	filters := []map[string]any{
		{"term": map[string]any{"user_id": q.UserID.String()}},
		{"term": map[string]any{"assistant_id": q.AssistantID.String()}},
		{"term": map[string]any{"epoch": q.Epoch}},
		{"bool": map[string]any{"must_not": map[string]any{"term": map[string]any{"is_deleted": true}}}},
	}
	body := map[string]any{
		"size": limit, "_source": false,
		"query": map[string]any{"function_score": map[string]any{
			"query": map[string]any{"bool": map[string]any{
				"filter": filters,
				"must": []map[string]any{{"multi_match": map[string]any{
					"query": q.QueryText, "fields": []string{"chunk_text^1.0", "chunk_text.en^0.8"}, "type": "best_fields",
				}}},
			}},
			"functions": []map[string]any{
				{"filter": map[string]any{"term": map[string]any{"item_type": "user_message"}}, "weight": 2.0},
				{"filter": map[string]any{"term": map[string]any{"item_type": "assistant_message"}}, "weight": 1.8},
				{"filter": map[string]any{"term": map[string]any{"item_type": "function_call"}}, "weight": 1.2},
				{"filter": map[string]any{"term": map[string]any{"item_type": "function_call_output"}}, "weight": 1.0},
				{"filter": map[string]any{"term": map[string]any{"item_type": "system_reminder"}}, "weight": 0.6},
			},
			"score_mode": "sum", "boost_mode": "multiply",
		}},
	}
	return c.runContextSearch(ctx, q.UserID.String(), body)
}

func (c *Client) runContextSearch(ctx context.Context, routing string, body map[string]any) ([]summary.ContextHit, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req := esapi.SearchRequest{Index: []string{c.contextIndex}, Body: bytes.NewReader(payload), Routing: []string{routing}}
	res, err := req.Do(ctx, c.es)
	if err != nil {
		return nil, fmt.Errorf("es search %s: %w", c.contextIndex, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == 404 {
		return nil, nil
	}
	if res.IsError() {
		return nil, fmt.Errorf("es search %s status %s: %s", c.contextIndex, res.Status(), strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Hits struct {
			Hits []struct {
				ID    string  "json:\"_id\""
				Score float64 "json:\"_score\""
			} "json:\"hits\""
		} "json:\"hits\""
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode es context search response: %w", err)
	}
	out := make([]summary.ContextHit, 0, len(parsed.Hits.Hits))
	for i, hit := range parsed.Hits.Hits {
		itemPart, chunkPart, ok := strings.Cut(hit.ID, ":")
		if !ok {
			continue
		}
		itemID, err := strconv.ParseInt(itemPart, 10, 64)
		if err != nil {
			continue
		}
		chunkIndex, err := strconv.Atoi(chunkPart)
		if err != nil {
			continue
		}
		out = append(out, summary.ContextHit{ItemID: itemID, ChunkIndex: chunkIndex, Score: hit.Score, Rank: i + 1})
	}
	return out, nil
}

func summaryMappingJSON(dims int) string {
	return fmt.Sprintf(`{
  "settings": {
    "number_of_shards": 6,
    "number_of_replicas": 0,
    "analysis": {
      "analyzer": {
        "yuki_index_analyzer": {"type": "custom", "tokenizer": "ik_max_word", "filter": ["lowercase"]},
        "yuki_search_analyzer": {"type": "custom", "tokenizer": "ik_smart", "filter": ["lowercase"]}
      }
    }
  },
  "mappings": {
    "_routing": {"required": true},
    "dynamic": "strict",
    "properties": {
      "id": {"type": "keyword"},
      "is_deleted": {"type": "boolean"},
      "user_id": {"type": "keyword"},
      "assistant_id": {"type": "keyword"},
      "summary_id": {"type": "keyword"},
      "epoch": {"type": "integer"},
      "chunk_index": {"type": "integer"},
      "heading_path": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer"},
      "content": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer", "fields": {"en": {"type": "text", "analyzer": "standard"}}},
      "lang": {"type": "keyword"},
      "time_from": {"type": "date"},
      "time_to": {"type": "date"},
      "created_at": {"type": "date"},
      "embedding": {"type": "dense_vector", "dims": %d, "index": true, "similarity": "cosine", "index_options": {"type": "int8_hnsw", "m": 16, "ef_construction": 128}}
    }
  }
}`, dims)
}

func contextMappingJSON() string {
	return `{
  "settings": {
    "number_of_shards": 12,
    "number_of_replicas": 0,
    "analysis": {
      "analyzer": {
        "yuki_index_analyzer": {"type": "custom", "tokenizer": "ik_max_word", "filter": ["lowercase"]},
        "yuki_search_analyzer": {"type": "custom", "tokenizer": "ik_smart", "filter": ["lowercase"]}
      }
    }
  },
  "mappings": {
    "_routing": {"required": true},
    "dynamic": "strict",
    "properties": {
      "id": {"type": "keyword"},
      "item_id": {"type": "keyword"},
      "item_type": {"type": "keyword"},
      "user_id": {"type": "keyword"},
      "assistant_id": {"type": "keyword"},
      "epoch": {"type": "integer"},
      "step_no": {"type": "integer"},
      "chunk_index": {"type": "integer"},
      "chunk_text": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer", "fields": {"en": {"type": "text", "analyzer": "standard"}}},
      "token_count": {"type": "integer"},
      "is_deleted": {"type": "boolean"},
      "created_at": {"type": "date"}
    }
  }
}`
}

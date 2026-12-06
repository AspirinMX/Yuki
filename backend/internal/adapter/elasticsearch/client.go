package elasticsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	es8 "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

const (
	DefaultEpisodicIndex = "yuki_episodic_v1"
	DefaultArchiveIndex  = "yuki_archive_v1"
)

// Config configures the official go-elasticsearch/v8 adapter.
type Config struct {
	Addresses     []string
	Username      string
	Password      string
	EpisodicIndex string
	ArchiveIndex  string
	EmbeddingDims int
}

// Client implements episodic.SearchIndex, archive.SearchIndex, and indexer.BulkWriter
// backed by github.com/elastic/go-elasticsearch/v8 with mandatory routing=user_id.
type Client struct {
	es            *es8.Client
	episodicIndex string
	archiveIndex  string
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
	arIdx := strings.TrimSpace(cfg.ArchiveIndex)
	if arIdx == "" {
		arIdx = DefaultArchiveIndex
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
		archiveIndex:  arIdx,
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

// EnsureIndices creates yuki_episodic_v1 and yuki_archive_v1 with analysis-ik + int8_hnsw mappings if missing.
func (c *Client) EnsureIndices(ctx context.Context) error {
	if err := c.ensureIndex(ctx, c.episodicIndex, episodicMappingJSON(c.embeddingDims)); err != nil {
		return err
	}
	return c.ensureIndex(ctx, c.archiveIndex, archiveMappingJSON(c.embeddingDims))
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
		buf        bytes.Buffer
		bulkOps    []indexer.BulkOp
		docDeletes []indexer.BulkOp
	)

	for _, op := range ops {
		ev := op.Event
		routing := ev.UserID.String()

		switch ev.EventType {
		case search.EventEpisodicUpsert:
			meta := map[string]any{
				"update": map[string]any{
					"_index":            c.episodicIndex,
					"_id":               ev.ID.String(),
					"retry_on_conflict": 3,
					"routing":           routing,
				},
			}
			doc := map[string]any{
				"id":               ev.ID.String(),
				"user_id":          ev.UserID.String(),
				"assistant_id":     ev.AssistantID.String(),
				"scope":            ev.Scope,
				"content":          ev.Content,
				"tags":             ev.Tags,
				"is_active":        ev.IsActive,
				"event_at":         ev.EventAt,
				"valid_from":       ev.ValidFrom,
				"valid_to":         ev.ValidTo,
				"superseded_by":    uuidPtrString(ev.SupersededBy),
				"source_seq_start": ev.SeqStart,
				"source_seq_end":   ev.SeqEnd,
				"created_at":       ev.CreatedAt,
				"updated_at":       ev.UpdatedAt,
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
					"_index":            c.episodicIndex,
					"_id":               ev.ID.String(),
					"retry_on_conflict": 3,
					"routing":           routing,
				},
			}
			patch := map[string]any{
				"doc": map[string]any{
					"is_active":     ev.IsActive,
					"valid_to":      ev.ValidTo,
					"superseded_by": uuidPtrString(ev.SupersededBy),
					"updated_at":    ev.UpdatedAt,
				},
				"doc_as_upsert": false,
			}
			writeNDJSONLine(&buf, meta)
			writeNDJSONLine(&buf, patch)
			bulkOps = append(bulkOps, op)

		case search.EventEpisodicDelete, search.EventArchiveChunkDelete:
			index := c.episodicIndex
			if ev.EventType == search.EventArchiveChunkDelete {
				index = c.archiveIndex
			}
			writeNDJSONLine(&buf, map[string]any{"update": map[string]any{
				"_index": index, "_id": ev.ID.String(), "routing": routing, "retry_on_conflict": 3,
			}})
			writeNDJSONLine(&buf, map[string]any{
				"doc": map[string]any{"is_deleted": true, "user_id": routing}, "doc_as_upsert": true,
			})
			bulkOps = append(bulkOps, op)

		case search.EventArchiveChunkUpsert:
			meta := map[string]any{
				"update": map[string]any{
					"_index":            c.archiveIndex,
					"_id":               ev.ID.String(),
					"retry_on_conflict": 3,
					"routing":           routing,
				},
			}
			doc := map[string]any{
				"id":           ev.ID.String(),
				"user_id":      ev.UserID.String(),
				"assistant_id": ev.AssistantID.String(),
				"doc_id":       uuidPtrString(ev.DocID),
				"scope":        ev.Scope,
				"source_type":  ev.SourceType,
				"asset_id":     uuidPtrString(ev.AssetID),
				"title":        ev.Title,
				"source_url":   ev.SourceURL,
				"chunk_index":  ev.ChunkIndex,
				"seq_start":    ev.SeqStart,
				"seq_end":      ev.SeqEnd,
				"content":      ev.Content,
				"token_count":  ev.TokenCount,
				"created_at":   ev.CreatedAt,
			}
			if len(op.Embedding) > 0 {
				doc["embedding"] = op.Embedding
			}
			writeNDJSONLine(&buf, meta)
			writeNDJSONLine(&buf, map[string]any{"doc": doc, "doc_as_upsert": true})
			bulkOps = append(bulkOps, op)

		case search.EventArchiveDocDelete:
			docDeletes = append(docDeletes, op)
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
			Errors bool                       `json:"errors"`
			Items  []map[string]bulkItemReply `json:"items"`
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
					// A state patch can run before the initial upsert.
					if reply.Status >= 400 &&
						!(reply.Status == 404 && bulkOps[i].Event.EventType == search.EventEpisodicPatchState) {
						errMsg := fmt.Sprintf("status %d", reply.Status)
						if reply.Error != nil && reply.Error.Reason != "" {
							errMsg = fmt.Sprintf("status %d: %s", reply.Status, reply.Error.Reason)
						}
						failed = append(failed, indexer.FailedOp{
							Event: bulkOps[i].Event,
							Error: errMsg,
						})
					}
				}
			}
		}
	}

	for _, delOp := range docDeletes {
		docID := delOp.Event.ID
		if delOp.Event.DocID != nil {
			docID = *delOp.Event.DocID
		}
		qBody, _ := json.Marshal(map[string]any{
			"script": map[string]any{"source": "ctx._source.is_deleted = true"},
			"query": map[string]any{
				"bool": map[string]any{
					"filter": []map[string]any{
						{"term": map[string]any{"user_id": delOp.Event.UserID.String()}},
						{"term": map[string]any{"doc_id": docID.String()}},
					},
				},
			},
		})
		res, err := c.es.UpdateByQuery(
			[]string{c.archiveIndex},
			c.es.UpdateByQuery.WithBody(bytes.NewReader(qBody)),
			c.es.UpdateByQuery.WithContext(ctx),
			c.es.UpdateByQuery.WithRouting(delOp.Event.UserID.String()),
		)
		if err != nil {
			return nil, fmt.Errorf("es update_by_query: %w", err)
		}
		res.Body.Close()
		if retryableIndexStatus(res.StatusCode) {
			return nil, fmt.Errorf("retryable es update_by_query status %s", res.Status())
		}
		if res.IsError() && res.StatusCode != 404 {
			failed = append(failed, indexer.FailedOp{Event: delOp.Event, Error: "update_by_query status " + res.Status()})
		}
	}

	return failed, nil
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

// SearchArchive runs dual-signal retrieval (BM25 + 512d kNN) on yuki_archive_v1 routed by user_id.
func (c *Client) SearchArchive(ctx context.Context, q archive.SearchQuery) ([]search.RankedHit, []search.RankedHit, error) {
	limit := q.CandidateLimit
	if limit <= 0 {
		limit = 40
	}

	filters := []map[string]any{
		{"term": map[string]any{"user_id": q.UserID.String()}},
		{"bool": map[string]any{"must_not": map[string]any{"term": map[string]any{"is_deleted": true}}}},
	}
	if q.SourceType != "" {
		filters = append(filters, map[string]any{"term": map[string]any{"source_type": q.SourceType}})
	}
	if q.DocID != nil && *q.DocID != uuid.Nil {
		filters = append(filters, map[string]any{"term": map[string]any{"doc_id": q.DocID.String()}})
	}
	switch q.Scope {
	case archive.ScopeAssistant:
		filters = append(filters,
			map[string]any{"term": map[string]any{"scope": archive.ScopeAssistant}},
			map[string]any{"term": map[string]any{"assistant_id": q.AssistantID.String()}},
		)
	case archive.ScopeUserVault:
		filters = append(filters, map[string]any{"term": map[string]any{"scope": archive.ScopeUserVault}})
	default:
		filters = append(filters, map[string]any{
			"bool": map[string]any{
				"should": []map[string]any{
					{
						"bool": map[string]any{
							"filter": []map[string]any{
								{"term": map[string]any{"scope": archive.ScopeAssistant}},
								{"term": map[string]any{"assistant_id": q.AssistantID.String()}},
							},
						},
					},
					{"term": map[string]any{"scope": archive.ScopeUserVault}},
				},
				"minimum_should_match": 1,
			},
		})
	}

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
							"fields": []string{"title^1.5", "content.code^1.3", "content^1.0"},
							"type":   "best_fields",
						},
					},
				},
			},
		},
	}
	bm25Hits, err := c.runSearchIDs(ctx, c.archiveIndex, q.UserID.String(), bm25Body)
	if err != nil {
		return nil, nil, err
	}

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
		vecHits, err = c.runSearchIDs(ctx, c.archiveIndex, q.UserID.String(), knnBody)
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

func archiveMappingJSON(dims int) string {
	return fmt.Sprintf(`{
  "settings": {
    "number_of_shards": 12,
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
      "doc_id": {"type": "keyword"},
      "scope": {"type": "keyword"},
      "source_type": {"type": "keyword"},
      "asset_id": {"type": "keyword"},
      "title": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer"},
      "source_url": {"type": "keyword"},
      "chunk_index": {"type": "integer"},
      "seq_start": {"type": "long"},
      "seq_end": {"type": "long"},
      "content": {"type": "text", "analyzer": "yuki_index_analyzer", "search_analyzer": "yuki_search_analyzer", "fields": {"code": {"type": "text", "analyzer": "yuki_code_analyzer"}}},
      "token_count": {"type": "integer"},
      "created_at": {"type": "date"},
      "embedding": {"type": "dense_vector", "dims": %d, "index": true, "similarity": "cosine", "index_options": {"type": "int8_hnsw", "m": 16, "ef_construction": 128}}
    }
  }
}`, dims)
}

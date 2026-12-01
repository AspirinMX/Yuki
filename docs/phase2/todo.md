# Phase 2 阶段 Todo 提案（预留）：`memory/episodic` 与 `memory/archive` 混合检索记忆

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) 第八章 · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **状态**：**V1 阶段暂不实施**，仅作架构演进提案保留；待 M0–M4 稳定运行后再启动。  
> **阶段目标**：基于 OpenAI Embeddings + PostgreSQL `pgvector` HNSW + Go `gse` 中英文分词 `tsvector` + `pg_trgm` + RRF 融合排序，落地情景记忆（`core/memory/episodic`）与全量归档知识库（`core/memory/archive`）。

---

## 一、任务提案清单（预留）

### 1. 混合检索底座与 OpenAI Embedding
- [ ] 在 `adapter/openai` 补充 Embeddings API 客户端（`text-embedding-3-small` 1536 维，支持批量打包与指数退避重试）
- [ ] 在 `core/memory/search` 实现纯 Go `gse` 中英文分词与 RRF（$k=60$）融合排序器
- [ ] 在 `backend/migrations/` 补充数据库迁移：`episodic_memories`（`vector(1536)` HNSW + `tsvector` GIN + `pg_trgm` GIN）与 `archive_documents` / `archive_chunks`（`halfvec(1536)` HNSW + `tsvector` GIN + `pg_trgm` GIN）

### 2. 情景记忆 (`core/memory/episodic`)
- [ ] 实现双时间有效态（`valid_from` / `valid_to` / `superseded_by`）CRUD 与事实更新冲突消解
- [ ] 支持 `scope = 'assistant'` 与单用户内跨助手共享 `scope = 'global_personal'`（严格限定同一 `user_id`）
- [ ] 实现向量 + 关键词混合检索（开启 `pgvector` `iterative_scan`）+ RRF + 时间衰减与重要度加权
- [ ] 扩展异步 Curator Agent 从历史对话提炼情景记忆，并向主 Agent 注册 `episodic_memory_search` / `episodic_memory_record` 工具

### 3. 全量归档与多模态知识库 (`core/memory/archive`)
- [ ] 实现历史对话原文切片归档（携带 `seq_start..seq_end`）、上传文档解析切片、媒体 OCR/ASR 派生文本入库与 Tavily `web_extract` 网页快照归档
- [ ] 实现深度混合检索 + 邻居切片扩展（Neighbor Expansion）+ `archive_search` 工具
- [ ] 补齐前端观测与手动管理接口（`/assistants/{id}/episodic-memories`、`/assistants/{id}/archive`）

---

## 二、阶段验收标准（预留）

1. 中文近义语义问句与中英文精确关键词/代码片段均能高准召命中 `episodic` 与 `archive`。
2. 事实变更时旧情景记忆自动标记 `valid_to` 并关联 `superseded_by`，不再污染默认检索。
3. 严格多用户隔离，单用户 `global_personal` 记忆绝不跨账号可见。

---

## 三、开发轮次记录（Round Logs）

<!-- 启动 Phase 2 后按 AGENTS.md 规范记录每轮计划、改动与差距 -->

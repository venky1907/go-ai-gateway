# go-ai-gateway
Prefix-safe AI inference &amp; token optimization reverse proxy in Go (TTFT, KV-cache alignment, and COGS metering)
# `go-ai-gateway` — Prefix-Safe AI Inference & Token Optimization Proxy

A lightweight, high-throughput reverse proxy in Go (`net/http`) sitting between client applications and OpenAI-compatible LLM endpoints to reduce **Time-To-First-Token (`TTFT`)**, preserve **upstream KV/Prompt Cache hits**, and cut **token COGS**.

---

## Architecture

```text
Client App (POST /v1/chat/completions)
        │
        ▼
┌───────────────────────────────────────────────────────────┐
│                      go-ai-gateway                        │
│                                                           │
│  1. Prefix-Safe Optimizer                                 │
│     ├── "system" messages ──► Preserved byte-for-byte     │
│     │                         (protects upstream KV cache)│
│     └── "user"/"tool"     ──► JSON compaction & whitespace│
│                               minification                │
│                                                           │
│  2. SHA-256 Exact Response Cache (sync.RWMutex)           │
│     ├── HIT  ──► Return immediately (<60µs, 0 tokens)     │
│     └── MISS ──► Forward to Upstream LLM + Telemetry Log  │
└───────────────────────────────────────────────────────────┘
        │
        ▼
Upstream LLM (OpenAI / Anthropic / Ollama / Built-in Mock)
```

---

## Key Features (v1)
* **OpenAI-Compatible Wire Protocol:** Drop-in replacement endpoint (`POST /v1/chat/completions`) configurable via `UPSTREAM_LLM_URL` and `UPSTREAM_API_KEY`.
* **Prefix-Safe Payload Compression:** Leaves static `system` prefixes untouched so upstream prompt caches (`Anthropic Prompt Caching` / `vLLM RadixAttention`) stay warm while compacting dynamic JSON payloads.
* **Sub-Millisecond Exact Response Cache:** Thread-safe in-memory store (`sync.RWMutex`) eliminating duplicate LLM round-trips and token spend.
* **Real-Time Token & COGS Metering:** Tracks raw vs. optimized prompt tokens, end-to-end latency, and estimated USD saved per request.
* **Zero-Cost Built-In Mock Upstream:** Includes `/mock/v1/chat/completions` for offline local benchmarking without API keys.

---

## Quick Start & Benchmark Results

```bash
# Run with built-in mock upstream (or set UPSTREAM_LLM_URL for OpenAI/Ollama)
go run main.go
```

### Observed Local Benchmark (`go-ai-gateway` v1)

| Request Type | Gateway Cache | End-to-End Latency | Prompt Tokens Sent | Speedup |
| :--- | :--- | :--- | :--- | :--- |
| Initial bloated JSON payload | `MISS` | `121.72 ms` | Optimized (`-11%` input tokens) | Baseline |
| Repeated identical payload | `HIT` | **`58.61 µs`** | **`0 tokens`** | **2,076x faster** |

---

## Roadmap (v2)
* [ ] Exact BPE tokenization via `tiktoken-go` (`cl100k_base` / `o200k_base`)




High-Level Map of main.go


Part	Lines	Component Name	Single Responsibility
1	1–17	Package & Imports	Pulls in Go standard library packages for HTTP, JSON, SHA-256 hashing, and thread locking.
2	19–39	Wire-Protocol Data Models	Defines OpenAI-compatible JSON structs (Message, ChatRequest, ChatResponse).
3	41–63	Thread-Safe Response Cache	Wraps a Go map with sync.RWMutex so concurrent requests can read/write safely.
4	65–107	Token, Compression & Hashing Helpers	Counts tokens, compacts dynamic JSON without touching system prompts, and creates SHA-256 keys.
5	109–113	COGS / Dollar Cost Calculator	Converts input and output token counts into exact USD spent or saved.
6	115–209	HTTP Server & Request Pipeline (main)	Exposes the mock LLM endpoint and the main /v1/chat/completions proxy pipeline.

* [ ] Real-time Server-Sent Events (`SSE`) streaming proxy with `http.Flusher` & `TTFT` tracking
* [ ] Complexity-based model router (`Budget/Fast` vs. `Frontier Reasoning`)
* [ ] Semantic embedding cache backed by Redis

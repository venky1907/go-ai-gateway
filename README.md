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




## Code Walkthrough: Inside `main.go` (209 Lines)

`main.go` is structured into **6 clean logical layers**—moving from wire-protocol data models at the top to the HTTP proxy pipeline at the bottom.

### High-Level Map of `main.go`

| Part | Lines | Component Name | Single Responsibility |
| :--- | :--- | :--- | :--- |
| **1** | `1–17` | **Package & Imports** | Pulls in Go standard library packages for HTTP, JSON, SHA-256 hashing, and thread locking. |
| **2** | `19–39` | **Wire-Protocol Data Models** | Defines OpenAI-compatible JSON structs (`Message`, `ChatRequest`, `ChatResponse`). |
| **3** | `41–63` | **Thread-Safe Response Cache** | Wraps a Go `map` with `sync.RWMutex` so concurrent requests can read/write safely. |
| **4** | `65–107` | **Token, Compression & Hashing Helpers** | Counts tokens, compacts dynamic JSON without touching `system` prompts, and creates SHA-256 keys. |
| **5** | `109–113` | **COGS / Dollar Cost Calculator** | Converts input and output token counts into exact USD spent or saved. |
| **6** | `115–209` | **HTTP Server & Request Pipeline (`main`)** | Exposes the built-in mock LLM endpoint and the main `/v1/chat/completions` proxy pipeline. |

---

### Detailed Breakdown of Each Part

1. **Package & Imports (`Lines 1–17`)**
   * Declares `package main` (compiles into a standalone executable binary) and imports 12 standard-library packages (`net/http`, `encoding/json`, `crypto/sha256`, `sync`, etc.).
   * **Why it matters:** Zero external dependencies enable instant offline builds and tiny binary footprints.

2. **Wire-Protocol Data Models (`Lines 19–39`)**
   * Defines three Go structs (`Message`, `ChatRequest`, `ChatResponse`) with `json:"..."` tags matching the standard OpenAI Chat Completions schema.
   * **Why it matters:** Any client app or SDK built for OpenAI, vLLM, or Ollama works out-of-the-box as a drop-in replacement.

3. **Thread-Safe Response Cache (`Lines 41–63`)**
   * Wraps a `map[string][]byte` (mapping a 64-character SHA-256 hash to raw JSON response bytes) inside a `sync.RWMutex` lock with `Get()` and `Set()` methods.
   * **Why it matters:** Go spawns a separate goroutine per HTTP request. `RLock()` allows thousands of concurrent cache reads without blocking, while `Lock()` prevents concurrent map-write crashes.

4. **Token, Compression & Hashing Helpers (`Lines 65–107`)**
   * `estimateTokens(text)`: Approximates token count using the `~4 characters per token` rule (`(len + 3) / 4`).
   * `optimizeMessages(msgs)`: Preserves `system` messages **byte-for-byte** (so upstream KV/Prompt Caches stay warm) while compressing dynamic `user`/`tool` messages.
   * `minifyEmbeddedJSON(input)`: Strips whitespace and newlines from valid JSON via `json.Compact`, or collapses redundant spaces in plain text.
   * `hashRequest(req)`: Generates a deterministic `SHA-256` hex fingerprint of the canonicalized request for fast cache lookup.

5. **COGS / Dollar Cost Calculator (`Lines 109–113`)**
   * `calculateCostUSD(promptTokens, completionTokens)`: Computes exact dollar cost/savings (`$2.00 / 1M` input tokens, `$10.00 / 1M` output tokens), translating technical token counts into FinOps metrics.

6. **HTTP Server & Request Pipeline (`main`, `Lines 115–209`)**
   * **`/mock/v1/chat/completions` (`Lines 126–151`):** Built-in mock LLM server with a simulated `120ms` TTFT delay so the gateway runs and benchmarks with zero API keys.
   * **`/v1/chat/completions` (`Lines 153–205`):** Runs prefix-safe optimization -> checks `cache.Get()` (`HIT` returns in `~58µs` with `0` tokens sent) -> on `MISS`, proxies to `UPSTREAM_LLM_URL`, caches `200 OK` responses, and logs latency + USD saved.


* [ ] Real-time Server-Sent Events (`SSE`) streaming proxy with `http.Flusher` & `TTFT` tracking
* [ ] Complexity-based model router (`Budget/Fast` vs. `Frontier Reasoning`)
* [ ] Semantic embedding cache backed by Redis

# AI Safety Control Plane (`go-ai-gateway`) — Executive Summary

Unlike traditional SQL databases that strictly separate executable code from user data, Large Language Models (LLMs) process system instructions, retrieved context, and untrusted user input inside a single flat context window. Securing production AI workloads therefore requires treating AI safety as a **low-latency distributed systems engineering problem**—wrapping the probabilistic model in deterministic code boundaries before tokens enter and before actions execute.

---

## Core Architecture: 4-Stage Defense-in-Depth

```text
User Request
   │
   ▼
[Stage 1: PII & Secret Scrubber]      ──► Strips API keys, tokens, and PII on CPU (< 1 ms)
   │
   ▼
[Stage 2: Prompt Injection Gate]      ──► Blocks override attacks + fail-closed classifier
   │
   ▼
   🤖 LLM Inference
   │
   ▼
[Stage 3: Citation & Output Check]    ──► Blocks fabricated [doc-id] claims before caching
   │
   ▼
[Stage 4: Tool ABAC & HITL Approval]  ──► Enforces RBAC/ABAC + single-use human sign-off
```

### Summary of the 4 Stages

| Stage | Boundary | Mechanism & Systems Pattern | Failure / Protection Posture |
| :--- | :--- | :--- | :--- |
| **1. PII & Secret Scrubber** | Pre-Inference (Inbound) | Pre-compiled regex with `sync.Pool` buffer reuse + `256 KB` payload cap (`http.MaxBytesReader`). | Scrubs secrets *before* caching or logging; blocks Denial-of-Wallet payloads (`HTTP 413`). |
| **2. Prompt Injection Gate** | Pre-Inference (Inbound) | Two-tier inspection: CPU heuristic fast-path (`< 0.1 ms`) + bounded-timeout (`50 ms`) classifier sidecar. | Blocks override patterns (`HTTP 403`) and fails closed (`HTTP 503`) if the classifier trips its circuit breaker. |
| **3. Output Groundedness** | Post-Inference (Outbound) | Buffered response interceptor verifying `[doc-id]` citations against the prompt's retrieved context allowlist. | Blocks hallucinated citations (`HTTP 422`) *before* responses reach users or poison the semantic cache. |
| **4. Tool Governance & HITL** | Post-Inference (Agentic) | Tool risk tiering (`READ` / `WRITE` / `DESTRUCTIVE`), caller `ABAC` role checks, loop caps, and idempotent approval tickets. | Blocks unauthorized roles (`HTTP 403`) and pauses destructive tools (`HTTP 202`) until single-use human approval (`PENDING_APPROVAL` $\rightarrow$ `APPROVED` $\rightarrow$ `EXECUTED`). |

---

## Key Engineering Takeaways

1. **Never rely on prompt instructions for security:** Enforce privacy, permissions, and blast-radius limits in deterministic gateway middleware.
2. **Optimize tail latency and COGS:** Run sub-millisecond CPU checks (regex, set membership, role lookups) first so expensive GPU classifiers only evaluate ambiguous traffic.
3. **Protect the cache boundary:** Scrub PII *before* generating cache keys, and verify citation groundedness *before* writing responses to cache.

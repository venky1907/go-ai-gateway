package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type ChatResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type ResponseCache struct {
	mu    sync.RWMutex
	store map[string][]byte
}

func NewResponseCache() *ResponseCache {
	return &ResponseCache{store: make(map[string][]byte)}
}

func (c *ResponseCache) Get(key string) ([]byte, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	val, ok := c.store[key]
	return val, ok
}

func (c *ResponseCache) Set(key string, val []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store[key] = val
}

func estimateTokens(text string) int {
	if len(text) == 0 {
		return 0
	}
	return (len(text) + 3) / 4
}

func optimizeMessages(msgs []Message) ([]Message, int, int) {
	rawTokens := 0
	optTokens := 0
	out := make([]Message, len(msgs))

	for i, m := range msgs {
		rawTokens += estimateTokens(m.Content)
		content := m.Content
		if m.Role != "system" {
			content = minifyEmbeddedJSON(content)
		}
		out[i] = Message{Role: m.Role, Content: content}
		optTokens += estimateTokens(content)
	}
	return out, rawTokens, optTokens
}

func minifyEmbeddedJSON(input string) string {
	trimmed := strings.TrimSpace(input)
	var buf bytes.Buffer
	if json.Valid([]byte(trimmed)) {
		if err := json.Compact(&buf, []byte(trimmed)); err == nil {
			return buf.String()
		}
	}
	return strings.Join(strings.Fields(input), " ")
}

func hashRequest(req ChatRequest) string {
	b, _ := json.Marshal(req)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func calculateCostUSD(promptTokens, completionTokens int) float64 {
	inCost := (float64(promptTokens) / 1_000_000.0) * 2.00
	outCost := (float64(completionTokens) / 1_000_000.0) * 10.00
	return inCost + outCost
}

func main() {
	upstreamURL := os.Getenv("UPSTREAM_LLM_URL")
	if upstreamURL == "" {
		upstreamURL = "http://localhost:8080/mock/v1/chat/completions"
	}
	apiKey := os.Getenv("UPSTREAM_API_KEY")

	cache := NewResponseCache()
	client := &http.Client{Timeout: 30 * time.Second}
	mux := http.NewServeMux()

	mux.HandleFunc("/mock/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req ChatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		time.Sleep(120 * time.Millisecond)

		pTokens := 0
		for _, m := range req.Messages {
			pTokens += estimateTokens(m.Content)
		}
		reply := "Processed optimized payload cleanly via mock upstream."
		cTokens := estimateTokens(reply)

		resp := ChatResponse{
			ID:    fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
			Model: req.Model,
		}
		resp.Choices = append(resp.Choices, struct {
			Message Message `json:"message"`
		}{Message: Message{Role: "assistant", Content: reply}})
		resp.Usage.PromptTokens = pTokens
		resp.Usage.CompletionTokens = cTokens
		resp.Usage.TotalTokens = pTokens + cTokens

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var req ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON payload", http.StatusBadRequest)
			return
		}
		if req.Model == "" {
			req.Model = "gpt-4o-mini"
		}

		optMsgs, rawTokens, optTokens := optimizeMessages(req.Messages)
		req.Messages = optMsgs
		tokensSavedByCompression := rawTokens - optTokens

		cacheKey := hashRequest(req)
		if cachedBytes, hit := cache.Get(cacheKey); hit {
			baselineCost := calculateCostUSD(rawTokens, 50)
			log.Printf("[CACHE HIT] latency=%v | raw_tokens=%d | sent_tokens=0 | est_saved=$%.6f",
				time.Since(start), rawTokens, baselineCost)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Gateway-Cache", "HIT")
			_, _ = w.Write(cachedBytes)
			return
		}

		payloadBytes, _ := json.Marshal(req)
		upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(payloadBytes))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		upReq.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			upReq.Header.Set("Authorization", "Bearer "+apiKey)
		}

		upResp, err := client.Do(upReq)
		if err != nil {
			http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
			return
		}
		defer upResp.Body.Close()

		respBytes, _ := io.ReadAll(upResp.Body)
		if upResp.StatusCode == http.StatusOK {
			cache.Set(cacheKey, respBytes)
		}

		costSaved := calculateCostUSD(tokensSavedByCompression, 0)
		log.Printf("[CACHE MISS] latency=%v | raw_in=%d | opt_in=%d | saved_tokens=%d ($%.6f)",
			time.Since(start), rawTokens, optTokens, tokensSavedByCompression, costSaved)

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Gateway-Cache", "MISS")
		w.WriteHeader(upResp.StatusCode)
		_, _ = w.Write(respBytes)
	})

	log.Println("go-ai-gateway listening on :8080 (POST /v1/chat/completions)")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

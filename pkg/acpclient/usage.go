package acpclient

import (
	"bytes"
	"encoding/json"
	"log"
	"strconv"

	"github.com/coder/acp-go-sdk"
	"github.com/mcpchecker/mcpchecker/pkg/tokens"
)

// ExtractUsageFromPromptResponse attempts to extract usage data from the
// PromptResponse Meta field. Returns nil if no usage data is found.
//
// Usage is extracted from Meta until a dedicated Usage field is added directly
// to the PromptResponse, as proposed in:
// https://agentclientprotocol.com/rfds/session-usage#context-window-and-cost-via-session%2Fupdate
func ExtractUsageFromPromptResponse(resp acp.PromptResponse) *tokens.Usage {
	if resp.Meta == nil {
		return nil
	}
	return parseUsageFromMeta(resp.Meta)
}

// ExtractUsageFromMeta attempts to extract usage data from the Meta field
// of session updates. Returns the LAST usage found since token counts are
// typically cumulative and reported at the end of a session.
// Returns nil if no usage data is found.
func ExtractUsageFromMeta(updates []acp.SessionUpdate) *tokens.Usage {
	var lastUsage *tokens.Usage
	for _, update := range updates {
		// Check AgentMessageChunk Meta
		if update.AgentMessageChunk != nil && update.AgentMessageChunk.Meta != nil {
			if usage := parseUsageFromMeta(update.AgentMessageChunk.Meta); usage != nil {
				lastUsage = usage
			}
		}
		// Check AgentThoughtChunk Meta
		if update.AgentThoughtChunk != nil && update.AgentThoughtChunk.Meta != nil {
			if usage := parseUsageFromMeta(update.AgentThoughtChunk.Meta); usage != nil {
				lastUsage = usage
			}
		}
		// Check ToolCall Meta
		if update.ToolCall != nil && update.ToolCall.Meta != nil {
			if usage := parseUsageFromMeta(update.ToolCall.Meta); usage != nil {
				lastUsage = usage
			}
		}
	}
	return lastUsage
}

func parseUsageFromMeta(meta acp.Meta) *tokens.Usage {
	usageData, ok := meta["usage"]
	if !ok {
		return nil
	}

	var usageMap map[string]any
	decoder := json.NewDecoder(bytes.NewReader(usageData))
	decoder.UseNumber()
	if err := decoder.Decode(&usageMap); err != nil {
		log.Printf("Warning: could not decode usage metadata: %v", err)
		return nil
	}

	usage := &tokens.Usage{}

	if v, ok := toInt64(usageMap["input_tokens"]); ok {
		usage.InputTokens = v
	}
	if v, ok := toInt64(usageMap["output_tokens"]); ok {
		usage.OutputTokens = v
	}
	if v, ok := toInt64(usageMap["total_tokens"]); ok {
		usage.TotalTokens = v
	}
	if v, ok := toInt64(usageMap["thought_tokens"]); ok {
		usage.ThoughtTokens = &v
	}
	if v, ok := toInt64(usageMap["cached_read_tokens"]); ok {
		usage.CachedReadTokens = &v
	}
	if v, ok := toInt64(usageMap["cached_write_tokens"]); ok {
		usage.CachedWriteTokens = &v
	}

	// Only return if we found meaningful data
	if usage.TotalTokens > 0 || usage.InputTokens > 0 || usage.OutputTokens > 0 {
		return usage
	}

	log.Printf("Warning: usage map found but contained no valid token counts: %v", usageMap)
	return nil
}

// toInt64 converts various numeric types to int64.
func toInt64(v any) (int64, bool) {
	if v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case float32:
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	case int32:
		return int64(n), true
	case json.Number:
		return toInt64(n.String())
	case string:
		if i, err := strconv.ParseInt(n, 10, 64); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(n, 64); err == nil {
			return int64(f), true
		}
		log.Printf("Warning: failed to parse token count from string: %q", n)
		return 0, false
	default:
		log.Printf("Warning: unexpected type for token count: %T (%v)", n, v)
		return 0, false
	}
}

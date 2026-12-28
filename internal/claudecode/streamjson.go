package claudecode

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)

// Event is a decoded stream-json line. Exactly one concrete type per event kind
// discovered in CLI 2.1.220 (see VERSIONS.md).
type Event interface{ eventKind() string }

// SystemInit is the first event the CLI emits: `{"type":"system","subtype":"init",...}`.
// It tells us which tools/MCP servers/model the CLI resolved for this turn.
type SystemInit struct {
	SessionID       string   `json:"session_id"`
	Model           string   `json:"model"`
	CLIVersion      string   `json:"claude_code_version"`
	PermissionMode  string   `json:"permissionMode"`
	APIKeySource    string   `json:"apiKeySource"`
	CWD             string   `json:"cwd"`
	Tools           []string `json:"tools"`
	MCPServers      []MCPServerStatus
	SlashCommands   []string `json:"slash_commands"`
	Agents          []string `json:"agents"`
	Skills          []string `json:"skills"`
	Plugins         []string `json:"plugins"`
	Capabilities    []string `json:"capabilities"`
	OutputStyle     string   `json:"output_style"`
	UUID            string   `json:"uuid"`
	FastModeState   string   `json:"fast_mode_state"`
	FastDisabledWhy string   `json:"fast_mode_disabled_reason"`
}

func (*SystemInit) eventKind() string { return "system/init" }

// MCPServerStatus mirrors `{"name":"...","status":"pending|connected|..."}`.
type MCPServerStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// RateLimit is a `{"type":"rate_limit_event",...}` event. The CLI emits one
// per turn after init. `ResetsAt` is observed to be Unix seconds.
type RateLimit struct {
	SessionID             string
	UUID                  string
	Status                string    // "allowed", "exhausted", ...
	ResetsAt              time.Time // from `rate_limit_info.resetsAt` (Unix seconds)
	RateLimitType         string    // e.g. "five_hour"
	OverageStatus         string    // "allowed", "rejected"
	OverageDisabledReason string    // e.g. "out_of_credits"
	IsUsingOverage        bool
}

func (*RateLimit) eventKind() string { return "rate_limit_event" }

// Content is one element of an assistant.message.content[] or user.message.content[] array.
// The CLI unions text, tool_use, tool_result, tool_reference, thinking, image, etc.
// We keep a loose decoding here — downstream code inspects Type.
type Content struct {
	Type      string         `json:"type"`
	Text      string         `json:"text,omitempty"`
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	// Content is left raw for nested shapes (e.g. tool_result inner content list).
	Content json.RawMessage `json:"content,omitempty"`
}

// AssistantMessage is a `{"type":"assistant",...}` event.
type AssistantMessage struct {
	SessionID string
	UUID      string
	Timestamp string
	RequestID string
	Content   []Content
}

func (*AssistantMessage) eventKind() string { return "assistant" }

// UserMessage is a `{"type":"user",...}` event — synthetic tool-result turns.
type UserMessage struct {
	SessionID string
	UUID      string
	Timestamp string
	Content   []Content
}

func (*UserMessage) eventKind() string { return "user" }

// Result is the final `{"type":"result",...}` event of a turn.
type Result struct {
	Subtype    string  `json:"subtype"`
	IsError    bool    `json:"is_error"`
	StopReason string  `json:"stop_reason"`
	NumTurns   int     `json:"num_turns"`
	DurationMS int     `json:"duration_api_ms"`
	TotalUSD   float64 `json:"total_cost_usd"`
	SessionID  string  `json:"session_id"`
	// Result is free text when the subtype is an error.
	Result string `json:"result,omitempty"`
}

func (*Result) eventKind() string { return "result" }

// Unknown holds any event with a `type` not yet recognised by this adapter.
// Keeping unknown events in the typed stream — rather than failing — lets the
// weekly canary spot drift while callers ignore new kinds safely.
type Unknown struct {
	Type string
	Raw  json.RawMessage
}

func (u *Unknown) eventKind() string { return "unknown/" + u.Type }

// DecodeStream reads one JSON event per line from r.
func DecodeStream(r io.Reader) ([]Event, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var out []Event
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		ev, err := decodeEvent(line)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("claudecode: scan: %w", err)
	}
	return out, nil
}

// DecodeFile is DecodeStream over a file path.
func DecodeFile(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return DecodeStream(f)
}

// decodeEvent dispatches on the `type` field.
func decodeEvent(line []byte) (Event, error) {
	var head struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, fmt.Errorf("claudecode: parse header: %w (line=%s)", err, string(line))
	}
	switch head.Type {
	case "system":
		if head.Subtype != "init" {
			return &Unknown{Type: head.Type + "/" + head.Subtype, Raw: append([]byte(nil), line...)}, nil
		}
		var v SystemInit
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("claudecode: system/init: %w", err)
		}
		// mcp_servers is a loose shape; decode separately.
		var mcpShim struct {
			MCPServers []MCPServerStatus `json:"mcp_servers"`
		}
		_ = json.Unmarshal(line, &mcpShim)
		v.MCPServers = mcpShim.MCPServers
		return &v, nil
	case "rate_limit_event":
		var shim struct {
			SessionID string `json:"session_id"`
			UUID      string `json:"uuid"`
			Info      struct {
				Status                string `json:"status"`
				ResetsAt              int64  `json:"resetsAt"`
				RateLimitType         string `json:"rateLimitType"`
				OverageStatus         string `json:"overageStatus"`
				OverageDisabledReason string `json:"overageDisabledReason"`
				IsUsingOverage        bool   `json:"isUsingOverage"`
			} `json:"rate_limit_info"`
		}
		if err := json.Unmarshal(line, &shim); err != nil {
			return nil, fmt.Errorf("claudecode: rate_limit_event: %w", err)
		}
		rl := &RateLimit{
			SessionID:             shim.SessionID,
			UUID:                  shim.UUID,
			Status:                shim.Info.Status,
			RateLimitType:         shim.Info.RateLimitType,
			OverageStatus:         shim.Info.OverageStatus,
			OverageDisabledReason: shim.Info.OverageDisabledReason,
			IsUsingOverage:        shim.Info.IsUsingOverage,
		}
		if shim.Info.ResetsAt > 0 {
			rl.ResetsAt = time.Unix(shim.Info.ResetsAt, 0).UTC()
		}
		return rl, nil
	case "assistant":
		var shim struct {
			SessionID string `json:"session_id"`
			UUID      string `json:"uuid"`
			Timestamp string `json:"timestamp"`
			RequestID string `json:"request_id"`
			Message   struct {
				Content []Content `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &shim); err != nil {
			return nil, fmt.Errorf("claudecode: assistant: %w", err)
		}
		return &AssistantMessage{
			SessionID: shim.SessionID,
			UUID:      shim.UUID,
			Timestamp: shim.Timestamp,
			RequestID: shim.RequestID,
			Content:   shim.Message.Content,
		}, nil
	case "user":
		var shim struct {
			SessionID string `json:"session_id"`
			UUID      string `json:"uuid"`
			Timestamp string `json:"timestamp"`
			Message   struct {
				Content []Content `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &shim); err != nil {
			return nil, fmt.Errorf("claudecode: user: %w", err)
		}
		return &UserMessage{
			SessionID: shim.SessionID,
			UUID:      shim.UUID,
			Timestamp: shim.Timestamp,
			Content:   shim.Message.Content,
		}, nil
	case "result":
		var v Result
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("claudecode: result: %w", err)
		}
		return &v, nil
	default:
		return &Unknown{Type: head.Type, Raw: append([]byte(nil), line...)}, nil
	}
}

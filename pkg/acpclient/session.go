package acpclient

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/coder/acp-go-sdk"
	"github.com/mcpchecker/mcpchecker/pkg/mcpproxy"
)

type session struct {
	mu               sync.Mutex
	cwd              string              // working directory for this session, used by ReadTextFile
	updates          []acp.SessionUpdate // track all the updates in a json serializable way for future analysis
	toolCallStatuses map[acp.ToolCallId]*acp.SessionToolCallUpdate
	mcpServers       mcpproxy.ServerManager
}

func NewSession(mcpServers mcpproxy.ServerManager, cwd string) *session {
	return &session{
		cwd:              cwd,
		updates:          make([]acp.SessionUpdate, 0),
		toolCallStatuses: make(map[acp.ToolCallId]*acp.SessionToolCallUpdate),
		mcpServers:       mcpServers,
	}
}

func (s *session) recordPermissionToolCall(call acp.ToolCallUpdate) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.toolCallStatusUpdateLocked(&acp.SessionToolCallUpdate{
		Meta:       call.Meta,
		Content:    call.Content,
		Kind:       call.Kind,
		Locations:  call.Locations,
		RawInput:   call.RawInput,
		RawOutput:  call.RawOutput,
		Status:     call.Status,
		Title:      call.Title,
		ToolCallId: call.ToolCallId,
	})
}

func (s *session) isAllowedToolCall(ctx context.Context, call acp.ToolCallUpdate) (bool, error) {
	title, hasTitle := call.Title.Value()
	if !hasTitle {
		s.mu.Lock()
		current := s.toolCallStatuses[call.ToolCallId]
		if current != nil {
			title, hasTitle = current.Title.Value()
		}
		s.mu.Unlock()
		if !hasTitle {
			return false, nil
		}
	}

	for _, srv := range s.mcpServers.GetMcpServers() {
		tools, err := srv.GetAllowedTools(ctx)
		if err != nil {
			return false, fmt.Errorf("failed to discover allowed tools for MCP server %q: %w", srv.GetName(), err)
		}
		for _, t := range tools {
			if t == nil {
				continue
			}

			if toolTitleProbablyMatches(title, t.Title, t.Name, srv.GetName()) {
				return true, nil
			}
		}
	}

	return false, nil
}

func (s *session) update(update acp.SessionUpdate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updates = append(s.updates, update)

	// handle tool call updates
	if start := update.ToolCall; start != nil {
		call := &acp.SessionToolCallUpdate{
			Kind:          acp.PatchSet(start.Kind),
			SessionUpdate: start.SessionUpdate,
			Status:        acp.PatchSet(start.Status),
			Title:         acp.PatchSet(start.Title),
			ToolCallId:    start.ToolCallId,
		}
		if start.Content != nil {
			call.Content = acp.PatchSet(start.Content)
		}
		if start.Locations != nil {
			call.Locations = acp.PatchSet(start.Locations)
		}
		if start.RawInput != nil {
			call.RawInput = acp.PatchSet(start.RawInput)
		}
		if start.RawOutput != nil {
			call.RawOutput = acp.PatchSet(start.RawOutput)
		}
		s.toolCallStatusUpdateLocked(call)
	}
	if update.ToolCallUpdate != nil {
		s.toolCallStatusUpdateLocked(update.ToolCallUpdate)
	}
}

// toolCallStatusUpdateLocked updates tool call status. Caller must hold s.mu.
func (s *session) toolCallStatusUpdateLocked(update *acp.SessionToolCallUpdate) {
	call, ok := s.toolCallStatuses[update.ToolCallId]
	if !ok {
		initial := *update
		s.toolCallStatuses[update.ToolCallId] = &initial
		return
	}

	// ACP tool-call updates treat null and omitted fields as unchanged.
	if _, set := update.Content.Value(); set {
		call.Content = update.Content
	}

	if _, set := update.Kind.Value(); set {
		call.Kind = update.Kind
	}

	if _, set := update.Locations.Value(); set {
		call.Locations = update.Locations
	}

	if _, set := update.RawInput.Value(); set {
		call.RawInput = update.RawInput
	}

	if _, set := update.RawOutput.Value(); set {
		call.RawOutput = update.RawOutput
	}

	if _, set := update.Status.Value(); set {
		call.Status = update.Status
	}

	if _, set := update.Title.Value(); set {
		call.Title = update.Title
	}
}

// toolTitleProbablyMatches helps find matching tool titles that we should approve
// from the spec, it is not clear how to tell which tool title matches which mcp tool
// Open discussion (without answers currently): https://github.com/orgs/agentclientprotocol/discussions/409
func toolTitleProbablyMatches(acpToolTitle, mcpToolTitle, mcpToolName, mcpServerName string) bool {
	if acpToolTitle == mcpToolTitle {
		return true
	}

	if acpToolTitle == mcpToolName {
		return true
	}

	if (strings.Contains(acpToolTitle, "mcp") || strings.Contains(acpToolTitle, mcpServerName)) &&
		strings.Contains(acpToolTitle, mcpToolName) {
		return true
	}

	return false
}

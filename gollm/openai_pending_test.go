package gollm

import (
	"testing"

	"github.com/openai/openai-go"
)

func toolCall(id, name, args string) openai.ChatCompletionMessageToolCall {
	var tc openai.ChatCompletionMessageToolCall
	tc.ID = id
	tc.Function.Name = name
	tc.Function.Arguments = args
	return tc
}

func TestPendingToolCallsReportsUnreportedCalls(t *testing.T) {
	want := toolCall("call_1", "kubectl_get", `{"resource":"pods"}`)

	var acc openai.ChatCompletionAccumulator
	acc.Choices = []openai.ChatCompletionChoice{{
		Message: openai.ChatCompletionMessage{ToolCalls: []openai.ChatCompletionMessageToolCall{want}},
	}}

	pending := pendingToolCalls(&acc, nil)
	if len(pending) != 1 || pending[0].ID != want.ID {
		t.Fatalf("pendingToolCalls() = %+v, want the accumulator's call", pending)
	}
}

func TestPendingToolCallsSkipsReportedCalls(t *testing.T) {
	reported := toolCall("call_1", "kubectl_get", `{"resource":"pods"}`)

	var acc openai.ChatCompletionAccumulator
	acc.Choices = []openai.ChatCompletionChoice{{
		Message: openai.ChatCompletionMessage{ToolCalls: []openai.ChatCompletionMessageToolCall{reported}},
	}}

	if got := pendingToolCalls(&acc, []openai.ChatCompletionMessageToolCall{reported}); len(got) != 0 {
		t.Fatalf("pendingToolCalls() = %+v, want none", got)
	}
}

func TestPendingToolCallsWithoutChoices(t *testing.T) {
	var acc openai.ChatCompletionAccumulator
	if got := pendingToolCalls(&acc, nil); len(got) != 0 {
		t.Fatalf("pendingToolCalls() = %+v, want none", got)
	}
}

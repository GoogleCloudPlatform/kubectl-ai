// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gollm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/genai"
)

// TestSendStreamingReplaysParallelCallsInOneTurn checks that a streamed response with
// parallel function calls and thought signatures is replayed as a single model turn,
// which Gemini 3+ requires, without the empty part the API sends with the final STOP.
func TestSendStreamingReplaysParallelCallsInOneTurn(t *testing.T) {
	chunks := []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"bash","args":{"command":"a"}},"thoughtSignature":"c2lnbmF0dXJl"}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"bash","args":{"command":"b"}}}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{}]},"finishReason":"STOP"}]}`,
	}
	var bodies []struct {
		Contents []*genai.Content `json:"contents"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Contents []*genai.Content `json:"contents"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("decoding request: %v", err)
		}
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		out := chunks
		if len(bodies) > 1 {
			out = []string{`{"candidates":[{"content":{"role":"model","parts":[{"text":"done"}]},"finishReason":"STOP"}]}`}
		}
		for _, c := range out {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
	}))
	defer srv.Close()

	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:      "test",
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	chat := (&GoogleAIClient{client: client}).StartChat("sys", "gemini-4-hydrogen")

	drain := func(contents ...any) {
		t.Helper()
		stream, err := chat.SendStreaming(context.Background(), contents...)
		if err != nil {
			t.Fatal(err)
		}
		for _, err := range stream {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	drain("list pods")
	drain(
		FunctionCallResult{Name: "bash", Result: map[string]any{"output": "a"}},
		FunctionCallResult{Name: "bash", Result: map[string]any{"output": "b"}},
	)

	if len(bodies) != 2 {
		t.Fatalf("got %d requests, want 2", len(bodies))
	}
	got := bodies[1].Contents
	if len(got) != 3 {
		t.Fatalf("second request has %d contents, want user, model, user", len(got))
	}
	model := got[1]
	if model.Role != "model" || len(model.Parts) != 2 {
		t.Fatalf("model turn = role %q with %d parts, want one turn with the 2 calls", model.Role, len(model.Parts))
	}
	if string(model.Parts[0].ThoughtSignature) != "signature" || model.Parts[1].ThoughtSignature != nil {
		t.Errorf("signature of the first call was not kept on the first call only")
	}
	if len(got[2].Parts) != 2 {
		t.Errorf("function responses = %d parts, want 2 in one user turn", len(got[2].Parts))
	}
}

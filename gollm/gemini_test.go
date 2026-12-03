// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gollm

import "testing"

func TestGoogleAIClientStartChatSamplingParams(t *testing.T) {
	tests := []struct {
		name                      string
		model                     string
		wantSamplingParams        bool
		wantSystemPromptInHistory bool
	}{
		{
			name:  "Gemini 3.8 model",
			model: "gemini-3.8-flash",
		},
		{
			name:  "Gemini 3.8 model with models prefix",
			model: "models/gemini-3.8-flash",
		},
		{
			name:  "Gemini 3.8 model with publisher path",
			model: "publishers/google/models/gemini-3.8-flash",
		},
		{
			name:  "Gemini 3.8 model with full Vertex resource name",
			model: "projects/p/locations/global/publishers/google/models/gemini-3.8-flash",
		},
		{
			name:  "Gemini 3.5 Flash-Lite",
			model: "gemini-3.5-flash-lite",
		},
		{
			name:  "Gemini 3.6 Flash",
			model: "gemini-3.6-flash",
		},
		{
			name:  "future Gemini major version",
			model: "gemini-4-flash",
		},
		{
			name:  "routed Gemini 2.5 Pro name",
			model: "gemini-2.5-pro",
		},
		{
			name:  "routed Gemini 2.5 Flash name",
			model: "gemini-2.5-flash",
		},
		{
			name:               "older Gemini model",
			model:              "gemini-2.5-flash-lite",
			wantSamplingParams: true,
		},
		{
			name:               "Gemini 3 Pro",
			model:              "gemini-3-pro",
			wantSamplingParams: true,
		},
		{
			name:               "Gemini 3.1 Pro preview",
			model:              "gemini-3.1-pro-preview",
			wantSamplingParams: true,
		},
		{
			name:                      "Gemma 3",
			model:                     "gemma-3-27b-it",
			wantSamplingParams:        true,
			wantSystemPromptInHistory: true,
		},
		{
			name:               "unparsable model name",
			model:              "my-tuned-model",
			wantSamplingParams: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chat := (&GoogleAIClient{}).StartChat("sys", tt.model).(*GeminiChat)
			config := chat.genConfig

			if config.MaxOutputTokens != 8192 {
				t.Errorf("MaxOutputTokens = %d, want 8192", config.MaxOutputTokens)
			}
			if tt.wantSystemPromptInHistory {
				if config.SystemInstruction != nil {
					t.Errorf("SystemInstruction = %#v, want nil", config.SystemInstruction)
				}
				if len(chat.history) != 1 || chat.history[0].Role != "user" || len(chat.history[0].Parts) != 1 || chat.history[0].Parts[0].Text != "sys" {
					t.Errorf("history = %#v, want first message containing sys", chat.history)
				}
			} else if config.SystemInstruction == nil || len(config.SystemInstruction.Parts) != 1 || config.SystemInstruction.Parts[0].Text != "sys" {
				t.Errorf("SystemInstruction = %#v, want one part containing sys", config.SystemInstruction)
			}

			if !tt.wantSamplingParams {
				if config.Temperature != nil || config.TopK != nil || config.TopP != nil {
					t.Errorf("sampling params = (%v, %v, %v), want all nil", config.Temperature, config.TopK, config.TopP)
				}
				return
			}

			if config.Temperature == nil || *config.Temperature != 1.0 {
				t.Errorf("Temperature = %v, want 1.0", config.Temperature)
			}
			if config.TopK == nil || *config.TopK != 40 {
				t.Errorf("TopK = %v, want 40", config.TopK)
			}
			if config.TopP == nil || *config.TopP != 0.95 {
				t.Errorf("TopP = %v, want 0.95", config.TopP)
			}
		})
	}
}

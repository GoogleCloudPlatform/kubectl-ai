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

package sessions

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/api"
)

func TestValidateSessionID(t *testing.T) {
	validIDs := []string{
		"20260102-1234",
		"abc",
		"ABC",
		"0123456789",
		"Session_01-aZ",
		"a",
		"Z",
		"0",
		"-",
		"_",
	}

	for _, id := range validIDs {
		t.Run("valid/"+id, func(t *testing.T) {
			if err := ValidateSessionID(id); err != nil {
				t.Errorf("ValidateSessionID(%q) returned unexpected error: %v", id, err)
			}
		})
	}

	invalidIDs := []struct {
		name string
		id   string
	}{
		{name: "empty", id: ""},
		{name: "dot", id: "."},
		{name: "double_dot", id: ".."},
		{name: "parent_traversal", id: "../escape"},
		{name: "nested_traversal", id: "foo/../bar"},
		{name: "forward_slash", id: "a/b"},
		{name: "leading_slash", id: "/abs"},
		{name: "trailing_slash", id: "abc/"},
		{name: "backslash", id: `a\b`},
		{name: "windows_traversal", id: `..\escape`},
		{name: "embedded_dot", id: "session.1"},
		{name: "leading_dot", id: ".hidden"},
		{name: "space_only", id: " "},
		{name: "embedded_space", id: "foo bar"},
		{name: "leading_space", id: " foo"},
		{name: "trailing_space", id: "foo "},
		{name: "tab", id: "foo\tbar"},
		{name: "newline", id: "foo\nbar"},
		{name: "colon", id: "foo:bar"},
		{name: "at_sign", id: "foo@bar"},
		{name: "null_byte", id: "foo\x00bar"},
		{name: "non_ascii_letter", id: "café"},
		{name: "non_ascii_digit", id: "session-１"},
	}

	for _, tc := range invalidIDs {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			err := ValidateSessionID(tc.id)
			if err == nil {
				t.Fatalf("ValidateSessionID(%q) returned nil, expected error", tc.id)
			}
			if !errors.Is(err, ErrInvalidSessionID) {
				t.Errorf("ValidateSessionID(%q) error = %v, want errors.Is(_, ErrInvalidSessionID)", tc.id, err)
			}
		})
	}
}

func TestFilesystemStore_ValidSessionIDs(t *testing.T) {
	store := newFilesystemStore(t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)

	validIDs := []string{
		"20260102-1234",
		"session_with-mixed_Chars123",
		"a",
	}

	for _, id := range validIDs {
		t.Run(id, func(t *testing.T) {
			sess := &api.Session{
				ID:           id,
				ProviderID:   "gemini",
				ModelID:      "gemini-2.5-pro",
				CreatedAt:    now,
				LastModified: now,
			}

			if err := store.CreateSession(sess); err != nil {
				t.Fatalf("CreateSession(%q) failed: %v", id, err)
			}

			got, err := store.GetSession(id)
			if err != nil {
				t.Fatalf("GetSession(%q) failed: %v", id, err)
			}
			if got.ID != id || got.ProviderID != "gemini" || got.ModelID != "gemini-2.5-pro" {
				t.Fatalf("GetSession(%q) = %+v, want matching ID/ProviderID/ModelID", id, got)
			}

			sess.ModelID = "gemini-2.5-flash"
			sess.LastModified = now.Add(time.Minute)
			if err := store.UpdateSession(sess); err != nil {
				t.Fatalf("UpdateSession(%q) failed: %v", id, err)
			}

			updated, err := store.GetSession(id)
			if err != nil {
				t.Fatalf("GetSession(%q) after update failed: %v", id, err)
			}
			if updated.ModelID != "gemini-2.5-flash" {
				t.Fatalf("updated ModelID = %q, want %q", updated.ModelID, "gemini-2.5-flash")
			}

			if err := store.DeleteSession(id); err != nil {
				t.Fatalf("DeleteSession(%q) failed: %v", id, err)
			}

			if _, err := store.GetSession(id); err == nil {
				t.Fatalf("GetSession(%q) after DeleteSession succeeded, expected error", id)
			}
		})
	}
}

func TestSessionManager_NewSessionFormatWithFilesystemStore(t *testing.T) {
	manager := &SessionManager{store: newFilesystemStore(t.TempDir())}

	sess, err := manager.NewSession(Metadata{
		ProviderID: "gemini",
		ModelID:    "gemini-2.5-pro",
	})
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}

	if err := ValidateSessionID(sess.ID); err != nil {
		t.Fatalf("generated session ID %q failed validation: %v", sess.ID, err)
	}

	// Verify YYYYMMDD-NNNN format.
	if len(sess.ID) != 13 || sess.ID[8] != '-' {
		t.Fatalf("generated session ID %q does not match YYYYMMDD-NNNN format", sess.ID)
	}

	found, err := manager.FindSessionByID(sess.ID)
	if err != nil {
		t.Fatalf("FindSessionByID(%q) failed: %v", sess.ID, err)
	}
	if found.ID != sess.ID {
		t.Fatalf("FindSessionByID(%q) returned ID %q", sess.ID, found.ID)
	}

	if err := manager.UpdateLastAccessed(found); err != nil {
		t.Fatalf("UpdateLastAccessed(%q) failed: %v", sess.ID, err)
	}

	if err := manager.DeleteSession(sess.ID); err != nil {
		t.Fatalf("DeleteSession(%q) failed: %v", sess.ID, err)
	}
}

func TestFilesystemStore_InvalidSessionIDs(t *testing.T) {
	root := t.TempDir()
	basePath := filepath.Join(root, "sessions")
	if err := os.MkdirAll(basePath, 0o755); err != nil {
		t.Fatalf("creating basePath: %v", err)
	}

	store := newFilesystemStore(basePath)

	// Create a legitimate session inside basePath that must remain untouched.
	existing := &api.Session{
		ID:           "20260102-1234",
		ProviderID:   "gemini",
		ModelID:      "gemini-2.5-pro",
		CreatedAt:    time.Now().UTC(),
		LastModified: time.Now().UTC(),
	}
	if err := store.CreateSession(existing); err != nil {
		t.Fatalf("creating existing session: %v", err)
	}

	// Place sentinel metadata files at basePath and in a sibling directory
	// outside basePath to verify invalid IDs do not read, overwrite, or delete them.
	sentinelContent := "providerID: sentinel\nmodelID: sentinel-model\n"
	baseSentinel := filepath.Join(basePath, "metadata.yaml")
	if err := os.WriteFile(baseSentinel, []byte(sentinelContent), 0o644); err != nil {
		t.Fatalf("writing base sentinel: %v", err)
	}

	outsideDir := filepath.Join(root, "outside")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("creating outside dir: %v", err)
	}
	outsideSentinel := filepath.Join(outsideDir, "metadata.yaml")
	if err := os.WriteFile(outsideSentinel, []byte(sentinelContent), 0o644); err != nil {
		t.Fatalf("writing outside sentinel: %v", err)
	}

	invalidIDs := []struct {
		name string
		id   string
	}{
		{name: "empty", id: ""},
		{name: "dot", id: "."},
		{name: "double_dot", id: ".."},
		{name: "parent_traversal", id: "../outside"},
		{name: "forward_slash", id: "a/b"},
		{name: "backslash", id: `a\b`},
		{name: "embedded_dot", id: "foo.bar"},
		{name: "space", id: "foo bar"},
		{name: "tab", id: "foo\tbar"},
		{name: "newline", id: "foo\nbar"},
		{name: "null_byte", id: "foo\x00bar"},
		{name: "non_ascii", id: "café"},
	}

	for _, tc := range invalidIDs {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.id
			if got, err := store.GetSession(id); err == nil {
				t.Errorf("GetSession(%q) succeeded with %+v, expected error", id, got)
			} else if !errors.Is(err, ErrInvalidSessionID) {
				t.Errorf("GetSession(%q) error = %v, want ErrInvalidSessionID", id, err)
			}

			sess := &api.Session{
				ID:           id,
				ProviderID:   "attacker",
				ModelID:      "attacker-model",
				CreatedAt:    time.Now().UTC(),
				LastModified: time.Now().UTC(),
			}

			if err := store.CreateSession(sess); err == nil {
				t.Errorf("CreateSession(%q) succeeded, expected error", id)
			} else if !errors.Is(err, ErrInvalidSessionID) {
				t.Errorf("CreateSession(%q) error = %v, want ErrInvalidSessionID", id, err)
			}

			if err := store.UpdateSession(sess); err == nil {
				t.Errorf("UpdateSession(%q) succeeded, expected error", id)
			} else if !errors.Is(err, ErrInvalidSessionID) {
				t.Errorf("UpdateSession(%q) error = %v, want ErrInvalidSessionID", id, err)
			}

			if err := store.DeleteSession(id); err == nil {
				t.Errorf("DeleteSession(%q) succeeded, expected error", id)
			} else if !errors.Is(err, ErrInvalidSessionID) {
				t.Errorf("DeleteSession(%q) error = %v, want ErrInvalidSessionID", id, err)
			}
		})
	}

	// Verify existing valid session and sentinel files were not touched.
	gotExisting, err := store.GetSession(existing.ID)
	if err != nil {
		t.Fatalf("existing session was affected: %v", err)
	}
	if gotExisting.ProviderID != "gemini" || gotExisting.ModelID != "gemini-2.5-pro" {
		t.Fatalf("existing session metadata changed: %+v", gotExisting)
	}

	for _, sentinelPath := range []string{baseSentinel, outsideSentinel} {
		data, err := os.ReadFile(sentinelPath)
		if err != nil {
			t.Fatalf("sentinel file %s was removed or unreadable: %v", sentinelPath, err)
		}
		if string(data) != sentinelContent {
			t.Fatalf("sentinel file %s was modified: got %q, want %q", sentinelPath, string(data), sentinelContent)
		}
	}

	// Verify no unexpected directories or files were created under basePath or root.
	baseEntries, err := os.ReadDir(basePath)
	if err != nil {
		t.Fatalf("reading basePath: %v", err)
	}
	if len(baseEntries) != 2 {
		t.Fatalf("unexpected entries in basePath: got %d, want 2 (existing session + metadata.yaml)", len(baseEntries))
	}

	rootEntries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("reading root: %v", err)
	}
	if len(rootEntries) != 2 {
		t.Fatalf("unexpected entries in root: got %d, want 2 (sessions + outside)", len(rootEntries))
	}
}

func TestFilesystemStore_NilSession(t *testing.T) {
	store := newFilesystemStore(t.TempDir())

	if err := store.CreateSession(nil); err == nil {
		t.Errorf("CreateSession(nil) succeeded, expected error")
	}
	if err := store.UpdateSession(nil); err == nil {
		t.Errorf("UpdateSession(nil) succeeded, expected error")
	}
}

// Copyright 2026 Lucas Verdante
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

package inferencefix

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
)

func testSource(t *testing.T) (communitySource, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return communitySource{key: pub}, key
}

func TestCommunitySignatureAndSchema(t *testing.T) {
	source, key := testSource(t)
	c := embeddedCatalog()
	signed, err := source.sign(key, c)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(signed, []byte("model_rules:")) {
		t.Fatal("published model rules")
	}
	got, err := source.verify(signed)
	if err != nil || !sameEntries(got, c) {
		t.Fatalf("snapshot mismatch %v", err)
	}
	_, other := testSource(t)
	if _, err := source.sign(other, c); err == nil {
		t.Fatal("wrong private key accepted")
	}
	_, body, _ := bytes.Cut(signed, []byte("\n"))
	signRaw := func(raw string) []byte {
		sig := ed25519.Sign(key, []byte(raw))
		return []byte(signatureHeader + base64.StdEncoding.EncodeToString(sig) + "\n" + raw)
	}
	for name, bad := range map[string][]byte{
		"unsigned":           body,
		"tampering":          append(bytes.Clone(signed), ' '),
		"rules":              signRaw(string(body) + "model_rules: []\n"),
		"multiple documents": signRaw(string(body) + "---\n{}\n"),
		"wrong schema":       signRaw(strings.Replace(string(body), "schema_version: 1", "schema_version: 2", 1)),
		"rollback":           signRaw("schema_version: 1\ncatalog_revision: 0\nbuild_fixes: []\n"),
		"missing fixes":      signRaw("schema_version: 1\ncatalog_revision: 1000\n"),
	} {
		if _, err := source.verify(bad); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	for name, mutate := range map[string]func(*catalog.ReviewedBuildFix){
		"managed option": func(f *catalog.ReviewedBuildFix) { f.Inference.RuntimeArgs = common.RuntimeArgs{"port": "1"} },
		"ID collision":   func(f *catalog.ReviewedBuildFix) { f.ID = "1234abcdef01" },
		"unknown rule":   func(f *catalog.ReviewedBuildFix) { f.ModelRule = "invalid" },
		"no digest":      func(f *catalog.ReviewedBuildFix) { f.Digest = "" },
		"two changes": func(f *catalog.ReviewedBuildFix) {
			f.Inference.RuntimeArgs = common.RuntimeArgs{"first": "1", "second": "2"}
		},
		"automatic hardware": func(f *catalog.ReviewedBuildFix) {
			f.Inference.RuntimeArgs = nil
			f.Alternative = "g6.xlarge"
			f.ApplyAutomatically = true
		},
	} {
		bad := embeddedCatalog()
		bad.Revision++
		mutate(&bad.Entries[0])
		if _, err := source.sign(key, bad); err == nil {
			t.Errorf("signed %s", name)
		}
	}
}

func TestCommunityCacheRefreshAndFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LVX_COMMUNITY_OFFLINE", "")
	s, key := testSource(t)
	next := embeddedCatalog()
	next.Revision++
	next.Entries[0].Inference.RuntimeArgs = common.RuntimeArgs{"new-option": "123"}
	next.Entries[0].ApplyAutomatically = true
	data, err := s.sign(key, next)
	if err != nil {
		t.Fatal(err)
	}
	var response atomic.Value
	response.Store(data)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.RequestURI() != "/community-v1.yaml" || r.ContentLength != 0 || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected catalog request %v", r)
		}
		body := response.Load().([]byte)
		if body == nil {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	s.url, s.client = server.URL+"/community-v1.yaml", server.Client()
	if _, fresh := s.cached(); fresh || calls.Load() != 0 {
		t.Fatal("inspection fetched a catalog")
	}
	for i := 0; i < 2; i++ {
		fixes := s.forAdd(t.Context())
		if len(fixes) == 0 || fixes[0].Inference.RuntimeArgs["new-option"] != "123" || !fixes[0].Automatic || calls.Load() != 1 {
			t.Fatal("missing verified fix or unnecessary refresh")
		}
	}
	if _, err := s.refresh(t.Context(), next); err != nil || calls.Load() != 2 {
		t.Fatal("forced update did not bypass TTL", err)
	}
	cache := filepath.Join(home, defaults.LocalConfigDir, "community-v1.yaml")
	then := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(cache, then, then); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LVX_COMMUNITY_OFFLINE", "1")
	if s.forAdd(t.Context())[0].Inference.RuntimeArgs["new-option"] != "123" || calls.Load() != 2 {
		t.Fatal("offline refresh")
	}
	t.Setenv("LVX_COMMUNITY_OFFLINE", "")
	response.Store([]byte(nil))
	if s.forAdd(t.Context())[0].Inference.RuntimeArgs["new-option"] != "123" || calls.Load() != 3 {
		t.Fatal("stale fallback failed")
	}
	old, err := s.sign(key, embeddedCatalog())
	if err != nil {
		t.Fatal(err)
	}
	changed := embeddedCatalog()
	changed.Revision = next.Revision
	conflict, err := s.sign(key, changed)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{old, conflict, []byte("bad"), make([]byte, maxCatalogBytes+1)} {
		response.Store(bad)
		if _, err := s.refresh(t.Context(), embeddedCatalog()); err == nil {
			t.Fatal("accepted invalid update")
		}
		cached, _, err := repository.ReadCommunityCache()
		if err != nil || !bytes.Equal(cached, data) {
			t.Fatal("failed update replaced cache")
		}
	}
	if err := os.WriteFile(cache, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := s.forAdd(t.Context()); len(got) == 0 || got[0].ID() != BuiltIn()[0].ID() {
		t.Fatal("missing bundled fallback")
	}
	if local, err := repository.ReadInferenceConfigs(); err != nil || local != nil {
		t.Fatal("touched Local catalog")
	}
}

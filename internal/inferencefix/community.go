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
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/repository"
)

// Set both at launch, after reviewing the public repository and the offline
// signing key's public half. No user, project or downloaded file sets trust.
const (
	CommunityRepository = ""
	CommunityPublicKey  = ""
	signatureHeader     = "# lvx-community-v1 ed25519 "
	maxCatalogBytes     = 2 << 20
	refreshAfter        = 24 * time.Hour
)

type CommunityCatalog struct {
	Schema   int                        `yaml:"schema_version"`
	Revision uint64                     `yaml:"catalog_revision"`
	Entries  []catalog.ReviewedBuildFix `yaml:"build_fixes"`
}

func embeddedCatalog() CommunityCatalog {
	return CommunityCatalog{Schema: 1, Revision: catalog.CommunityRevision(), Entries: catalog.BuildFixes()}
}

func (c CommunityCatalog) fixes() []Fix {
	fixes := make([]Fix, 0, len(c.Entries))
	for _, entry := range c.Entries {
		fixes = append(fixes, Fix(entry.InferenceConfig))
	}
	return fixes
}

type communitySource struct {
	url    string
	key    ed25519.PublicKey
	client *http.Client
}

var repoSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_][A-Za-z0-9._-]*$`)
var communityID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$`)
var localID = regexp.MustCompile(`^[0-9a-f]{12}$`)

func configuredSource() (communitySource, error) {
	key, err := base64.StdEncoding.DecodeString(CommunityPublicKey)
	if !repoSlug.MatchString(CommunityRepository) || err != nil || len(key) != ed25519.PublicKeySize {
		return communitySource{}, errors.New("Community updates are not configured in this build. The bundled catalog is available with lvx ic list")
	}
	return communitySource{
		url: "https://raw.githubusercontent.com/" + CommunityRepository + "/community-v1/community-v1.yaml",
		key: key, client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

// Authenticate the exact YAML bytes before decoding, including on cache hits.
// The downloaded schema has no model rules, URLs or trust settings.
func (s communitySource) verify(data []byte) (CommunityCatalog, error) {
	var c CommunityCatalog
	if len(data) > maxCatalogBytes {
		return c, errors.New("oversized Community catalog")
	}
	header, body, ok := bytes.Cut(data, []byte("\n"))
	encoded, hasPrefix := strings.CutPrefix(string(header), signatureHeader)
	if !ok || !hasPrefix || len(encoded) != base64.StdEncoding.EncodedLen(ed25519.SignatureSize) {
		return c, errors.New("invalid Community catalog envelope")
	}
	sig, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || !ed25519.Verify(s.key, body, sig) {
		return c, errors.New("invalid Community catalog signature")
	}
	dec := yaml.NewDecoder(bytes.NewReader(body))
	dec.KnownFields(true)
	if dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF || c.Schema != 1 || c.Revision < catalog.CommunityRevision() || c.Entries == nil {
		return c, errors.New("unsupported or outdated Community catalog")
	}
	if err := catalog.ValidateReviewedFixes(catalog.ModelRules(), c.Entries); err != nil {
		return c, err
	}
	for i, entry := range c.Entries {
		if !communityID.MatchString(entry.ID) || localID.MatchString(entry.ID) {
			return c, errors.New("invalid Community fix ID")
		}
		c.Entries[i].Automatic = entry.ApplyAutomatically
	}
	if c.Revision == catalog.CommunityRevision() && !sameEntries(c, embeddedCatalog()) {
		return c, errors.New("Community catalog conflicts with the bundled revision")
	}
	if err := validate(c.fixes()); err != nil {
		return c, err
	}
	return c, nil
}

func (s communitySource) cached() (CommunityCatalog, bool) {
	data, mtime, err := repository.ReadCommunityCache()
	if err == nil && len(data) > 0 {
		if c, err := s.verify(data); err == nil {
			age := time.Since(mtime)
			return c, age >= 0 && age < refreshAfter
		}
	}
	return embeddedCatalog(), false
}

func (s communitySource) refresh(ctx context.Context, current CommunityCatalog) (CommunityCatalog, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return current, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return current, fmt.Errorf("download Community catalog: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return current, fmt.Errorf("Community catalog download returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil || len(data) > maxCatalogBytes {
		return current, errors.New("unreadable or oversized Community catalog")
	}
	next, err := s.verify(data)
	if err != nil {
		return current, err
	}
	err = repository.UpdateCommunityCache(func(previous []byte) ([]byte, error) {
		if old, err := s.verify(previous); err == nil && old.Revision > current.Revision {
			current = old
		}
		if next.Revision < current.Revision {
			return nil, errors.New("refusing an older Community catalog revision")
		}
		if next.Revision == current.Revision && !sameEntries(next, current) {
			return nil, errors.New("Community catalog changed without a revision increase")
		}
		return data, nil
	})
	if err != nil {
		return current, err
	}
	return next, nil
}

func sameEntries(a, b CommunityCatalog) bool {
	left, err := yaml.Marshal(a.Entries)
	if err != nil {
		return false
	}
	right, err := yaml.Marshal(b.Entries)
	return err == nil && bytes.Equal(left, right)
}

// CommunityEntries is intentionally read-only for list, show and contribute.
func CommunityEntries() []catalog.ReviewedBuildFix {
	s, err := configuredSource()
	if err != nil {
		return catalog.BuildFixes()
	}
	current, _ := s.cached()
	return current.Entries
}

func CommunityForAdd(ctx context.Context) []Fix {
	s, err := configuredSource()
	if err != nil {
		return BuiltIn()
	}
	return s.forAdd(ctx)
}

func (s communitySource) forAdd(ctx context.Context) []Fix {
	current, fresh := s.cached()
	if !fresh && os.Getenv("LVX_COMMUNITY_OFFLINE") != "1" {
		var err error
		current, err = s.refresh(ctx, current)
		if err != nil {
			clioutput.WarnNotice(ctx, "Community catalog update failed. Using revision %d. %v", current.Revision, err)
		}
	}
	return current.fixes()
}

func UpdateCommunity(ctx context.Context) error {
	if os.Getenv("LVX_COMMUNITY_OFFLINE") == "1" {
		return errors.New("Community updates are disabled by LVX_COMMUNITY_OFFLINE=1")
	}
	s, err := configuredSource()
	if err != nil {
		return err
	}
	current, _ := s.cached()
	next, err := s.refresh(ctx, current)
	if err != nil {
		return fmt.Errorf("Community update failed. Keeping revision %d. %w", next.Revision, err)
	}
	clioutput.InfoNotice(ctx, "Verified Community catalog revision %d with %d build fixes. Existing images are unchanged.", next.Revision, len(next.Entries))
	return nil
}

// SignCommunityCatalog is for the offline maintainer tool. Verify the output
// with the same trust anchor and schema the installed CLI will use.
func SignCommunityCatalog(key ed25519.PrivateKey) ([]byte, error) {
	source, err := configuredSource()
	if err != nil {
		return nil, err
	}
	return source.sign(key, embeddedCatalog())
}

func (s communitySource) sign(key ed25519.PrivateKey, c CommunityCatalog) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize || !s.key.Equal(key.Public()) {
		return nil, errors.New("signing key does not match the Community public key")
	}
	body, err := yaml.Marshal(c)
	if err != nil {
		return nil, err
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(key, body))
	data := append([]byte(signatureHeader+signature+"\n"), body...)
	if _, err = s.verify(data); err != nil {
		return nil, err
	}
	return data, nil
}

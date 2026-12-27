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
	"strings"

	"lvx-deploy/internal/catalog"
)

// MatchKind orders evidence for a single setting. A different runtime version
// normally has a different digest. A changed digest under the same tag is not
// a version change and must not qualify for a prompt.
type MatchKind int

const (
	unrelated MatchKind = iota
	DifferentInstance
	DifferentVersion
	Exact
)

type Match struct {
	Fix
	Kind   MatchKind
	Source string
}

func matchKind(saved, target catalog.InferenceTarget) MatchKind {
	if saved.RepoID != target.RepoID || saved.Revision != target.Revision || saved.Runtime != target.Runtime {
		return unrelated
	}
	if saved.Tag != target.Tag {
		if saved.InstanceType == target.InstanceType && strings.TrimPrefix(saved.Tag, "v") != strings.TrimPrefix(target.Tag, "v") {
			return DifferentVersion
		}
		return unrelated
	}
	if saved.Digest != target.Digest {
		return unrelated
	}
	if saved.InstanceType != target.InstanceType {
		return DifferentInstance
	}
	return Exact
}

// Matches keeps the strongest evidence per flag, regardless of file order.
// Local values win for an identical target. If several releases have the
// same fix, offer it once.
func Matches(target catalog.InferenceTarget, local, builtIn []Fix) []Match {
	if !validTarget(target) {
		return nil
	}
	best := map[string]MatchKind{}
	seen := map[string]bool{}
	var candidates []Match
	for _, source := range []struct {
		name  string
		fixes []Fix
	}{{"Local catalog", local}, {"Community catalog", builtIn}} {
		for _, f := range source.fixes {
			kind := matchKind(f.InferenceTarget, target)
			if kind == unrelated || (f.Alternative != "" && kind == DifferentInstance) {
				continue
			}
			id := f.ID()
			if seen[id] {
				continue
			}
			seen[id] = true
			flag, _ := f.setting()
			best[flag] = max(best[flag], kind)
			candidates = append(candidates, Match{Fix: f, Kind: kind, Source: source.name})
		}
	}
	var matches []Match
	offered := map[string]bool{}
	for _, m := range candidates {
		flag, _ := m.setting()
		if m.Kind != best[flag] || offered[m.Change()] {
			continue
		}
		offered[m.Change()] = true
		matches = append(matches, m)
	}
	return matches
}

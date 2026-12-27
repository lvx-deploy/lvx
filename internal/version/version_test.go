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

package version

import (
	"runtime/debug"
	"testing"
)

func TestDevelopmentBuild(t *testing.T) {
	const revision = "0123456789abcdef0123456789abcdef01234567"
	for _, tt := range []struct {
		name     string
		build    *debug.BuildInfo
		commit   string
		modified bool
	}{
		{"no metadata", nil, "unknown", false},
		{"no VCS", &debug.BuildInfo{}, "unknown", false},
		{"clean", &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: revision},
			{Key: "vcs.modified", Value: "false"},
			{Key: "vcs.time", Value: "2026-01-01T00:00:00Z"},
		}}, revision, false},
		{"modified", &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs.modified", Value: "true"},
			{Key: "vcs.revision", Value: revision},
		}}, revision, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := buildInfo(tt.build)
			if got.Version != "0.0.0-dev" || got.Commit != tt.commit || got.Modified != tt.modified || got.Built != "unknown" {
				t.Fatalf("unexpected development metadata: %+v", got)
			}
		})
	}
}

func TestReleaseMetadata(t *testing.T) {
	v, c, b := CurrentCLIVer, GitCommit, BuildTime
	t.Cleanup(func() { CurrentCLIVer, GitCommit, BuildTime = v, c, b })
	CurrentCLIVer, GitCommit, BuildTime = "1.2.3", "abcdef0123456789", "2026-01-02T03:04:05Z"
	got := buildInfo(&debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "different"},
	}})
	if got.Version != CurrentCLIVer || got.Commit != GitCommit || got.Built != BuildTime {
		t.Fatalf("lost injected metadata: %+v", got)
	}
	got.Platform = "linux/amd64"
	want := "Version:    1.2.3\nCommit:     abcdef01\nBuilt:      2026-01-02T03:04:05Z\nPlatform:   linux/amd64\n"
	if got.String() != want {
		t.Fatalf("release output = %q, want %q", got.String(), want)
	}
}

func TestModifiedCommitDisplay(t *testing.T) {
	info := Info{Version: "0.0.0-dev", Commit: "0123456789abcdef", Modified: true, Built: "unknown", Platform: "darwin/arm64"}
	want := "Version:    0.0.0-dev\nCommit:     01234567 (modified)\nBuilt:      unknown\nPlatform:   darwin/arm64\n"
	if info.String() != want {
		t.Fatalf("development output = %q, want %q", info.String(), want)
	}
}

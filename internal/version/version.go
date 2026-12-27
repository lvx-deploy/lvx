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
	"fmt"
	"runtime"
	"runtime/debug"

	"lvx-deploy/internal/defaults"
)

var (
	// scripts/build-release.sh sets these via -ldflags. Ordinary builds stay
	// development builds even when the source happens to be at a release tag.
	CurrentCLIVer = "0.0.0-dev"
	GitCommit     = ""
	BuildTime     = "unknown"
)

// Info holds all version information
type Info struct {
	Name     string `json:"name" yaml:"name"`
	Version  string `json:"version" yaml:"version"`
	Commit   string `json:"commit" yaml:"commit"`
	Modified bool   `json:"modified" yaml:"modified"`
	Built    string `json:"built" yaml:"built"`
	Platform string `json:"platform" yaml:"platform"`
}

// GetInfo returns the complete version information
func GetInfo() Info {
	build, _ := debug.ReadBuildInfo()
	return buildInfo(build)
}

func buildInfo(build *debug.BuildInfo) Info {
	info := Info{
		Name:     defaults.ProductDisplayName,
		Version:  CurrentCLIVer,
		Commit:   GitCommit,
		Built:    BuildTime,
		Platform: fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
	}
	if build != nil {
		for _, setting := range build.Settings {
			switch setting.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = setting.Value
				}
			case "vcs.modified":
				info.Modified = setting.Value == "true"
			}
		}
	}
	if info.Commit == "" {
		info.Commit = "unknown"
	}
	return info
}

// String returns the text formatted version output
func (i Info) String() string {
	commit := i.Commit
	if len(commit) > 8 {
		commit = commit[:8]
	}
	if i.Modified {
		commit += " (modified)"
	}
	return fmt.Sprintf(`Version:    %s
Commit:     %s
Built:      %s
Platform:   %s
`,
		i.Version,
		commit,
		i.Built,
		i.Platform,
	)
}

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

package clioutput

import (
	"context"
	"fmt"
)

// WarnNotice writes a non-fatal warning to stderr when ctx carries a command Session
// (via WithPresenter / root PersistentPreRunE); otherwise Warnf. Unrelated to IAM operator_roles.
func WarnNotice(ctx context.Context, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if s := SessionFromContext(ctx); s != nil {
		_ = s.Warn("%s", msg)
		return
	}
	Warnf("%s", msg)
}

// InfoNotice writes an info line to stdout when ctx carries a command Session; otherwise Infof.
func InfoNotice(ctx context.Context, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if s := SessionFromContext(ctx); s != nil {
		_ = s.Info("%s", msg)
		return
	}
	Infof("%s", msg)
}

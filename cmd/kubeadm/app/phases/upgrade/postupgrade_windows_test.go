//go:build windows

/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package upgrade

import (
	"path/filepath"
	"testing"
)

func setupInvalidStatKubeletDir(t *testing.T) string {
	t.Helper()
	// On Windows, stat through a regular file returns ERROR_PATH_NOT_FOUND
	// (which os.IsNotExist treats as true); a reserved character in the path
	// component triggers Win32 ERROR_INVALID_NAME (!os.IsNotExist) without
	// NUL-byte hacks or privilege assumptions.
	return filepath.Join(t.TempDir(), "invalid:dir")
}

/**
*
* Licensed to the Apache Software Foundation (ASF) under one
* or more contributor license agreements. See the NOTICE file
* distributed with this work for additional information
* regarding copyright ownership. The ASF licenses this file
* to you under the Apache License, Version 2.0 (the
* "License"); you may not use this file except in compliance
* with the License. You may obtain a copy of the License at
*
* http://www.apache.org/licenses/LICENSE-2.0
*
* Unless required by applicable law or agreed to in writing,
* software distributed under the License is distributed on an
* "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
* KIND, either express or implied. See the License for the
* specific language governing permissions and limitations
* under the License.
 */

package model_test

import (
	"path/filepath"
	"testing"

	model "github.com/apache/airavata/api/data/model"
)

func TestAiravataDataStorageResolveStaysInside(t *testing.T) {
	root := filepath.Join(t.TempDir(), "alice")
	s := &model.AiravataDataStorage{RootDirectory: &root}

	for in, want := range map[string]string{
		"a.txt":               "a.txt",
		"/uploads/x/a.txt":    "uploads/x/a.txt",
		"../../etc/passwd":    "etc/passwd",
		"uploads/../../a.txt": "a.txt",
		`dir\a.txt`:           "dir/a.txt",
	} {
		got, err := s.Resolve(in)
		if err != nil {
			t.Errorf("Resolve(%q): %v", in, err)
			continue
		}
		if w := filepath.Join(root, filepath.FromSlash(want)); got != w {
			t.Errorf("Resolve(%q) = %q, want %q", in, got, w)
		}
	}
	for _, in := range []string{"", "/", ".", ".."} {
		if _, err := s.Resolve(in); err == nil {
			t.Errorf("Resolve(%q) succeeded, want an error", in)
		}
	}
}

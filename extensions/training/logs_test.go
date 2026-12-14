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

package training

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// readLocal runs the read command against a local file with sh, as the cluster would
// over SSH, and parses what it printed.
func readLocal(t *testing.T, file string, offset, limit int64) *LogChunk {
	t.Helper()
	out, err := exec.Command("sh", "-c", readLogCommand(file, offset, limit)).Output()
	if err != nil {
		t.Fatalf("read command: %v", err)
	}
	chunk, err := parseLogRead(file, string(out), limit)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return chunk
}

func TestReadLogCommandReadsFromOffsetAndTail(t *testing.T) {
	file := filepath.Join(t.TempDir(), "stdout.txt")
	if err := os.WriteFile(file, []byte("epoch 1\nepoch 2\nepoch 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	head := readLocal(t, file, 0, 8)
	if !head.Exists || head.Size != 24 || head.Data != "epoch 1\n" || head.Offset != 0 || head.NextOffset != 8 {
		t.Errorf("head = %+v", head)
	}
	next := readLocal(t, file, head.NextOffset, 1<<10)
	if next.Data != "epoch 2\nepoch 3\n" || next.NextOffset != 24 {
		t.Errorf("next = %+v", next)
	}
	tail := readLocal(t, file, -1, 8)
	if tail.Data != "epoch 3\n" || tail.Offset != 16 || tail.NextOffset != 24 {
		t.Errorf("tail = %+v", tail)
	}
	// Caught up: nothing new, and the offset stays where it was.
	if done := readLocal(t, file, 24, 8); done.Data != "" || done.NextOffset != 24 {
		t.Errorf("caught up = %+v", done)
	}
	// An offset past the end, as after the file was truncated, reads from its end.
	if past := readLocal(t, file, 100, 8); past.Data != "" || past.Offset != 24 {
		t.Errorf("past the end = %+v", past)
	}
}

func TestReadLogCommandReportsAMissingFile(t *testing.T) {
	chunk := readLocal(t, filepath.Join(t.TempDir(), "stderr.txt"), -1, 8)
	if chunk.Exists || chunk.Data != "" || chunk.Size != 0 {
		t.Errorf("missing file = %+v", chunk)
	}
}

// A path with spaces and quotes reaches the shell as one argument.
func TestReadLogCommandQuotesThePath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "it's a dir")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "stdout.txt")
	if err := os.WriteFile(file, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if chunk := readLocal(t, file, 0, 8); chunk.Data != "ok" {
		t.Errorf("quoted path = %+v", chunk)
	}
}

// A chunk boundary inside a multi-byte character is moved to the character's edge, and
// the offsets with it, so nothing is lost or garbled between reads.
func TestParseLogReadCutsAtCharacterBoundaries(t *testing.T) {
	file := filepath.Join(t.TempDir(), "stdout.txt")
	text := "loss→0.5\n" // the arrow is three bytes, at offsets 4..6
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	first := readLocal(t, file, 0, 6) // stops inside the arrow
	if first.Data != "loss" || first.NextOffset != 4 {
		t.Errorf("first = %+v, want it cut before the arrow", first)
	}
	rest := readLocal(t, file, first.NextOffset, 64)
	if rest.Data != "→0.5\n" {
		t.Errorf("rest = %q", rest.Data)
	}
	mid := readLocal(t, file, 5, 64) // starts inside the arrow
	if mid.Data != "0.5\n" || mid.Offset != 7 {
		t.Errorf("mid = %+v, want it to start after the arrow", mid)
	}
}

// A login shell's banner ahead of the report is passed over.
func TestParseLogReadSkipsABanner(t *testing.T) {
	out := "Welcome to the cluster\n" + logMarker + " 5 0\nhello"
	chunk, err := parseLogRead("/w/stdout.txt", out, 64)
	if err != nil {
		t.Fatal(err)
	}
	if chunk.Data != "hello" || chunk.Size != 5 {
		t.Errorf("chunk = %+v", chunk)
	}
	if _, err := parseLogRead("/w/stdout.txt", "no header here", 64); err == nil {
		t.Error("output without a header parsed")
	}
}

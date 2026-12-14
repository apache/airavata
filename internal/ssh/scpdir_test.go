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

package ssh

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scpPair connects a source and a sink of the scp protocol as the remote scp would sit
// between them, runs both, and returns the sink's error and then the source's.
func scpPair(source func(r *bufio.Reader, w io.Writer) error, sink func(r *bufio.Reader, w io.Writer) error) (error, error) {
	toSink, fromSource := io.Pipe()
	toSource, fromSink := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := source(bufio.NewReader(toSource), fromSource)
		fromSource.CloseWithError(err)
		done <- err
	}()
	sinkErr := sink(bufio.NewReader(toSink), fromSink)
	fromSink.CloseWithError(sinkErr)
	toSink.Close()
	return sinkErr, <-done
}

// A directory sent with sendSCPDirEntries, wrapped in the top-level D/E a remote
// scp -r -f sends, is received whole by receiveSCPDir: nested files and empty
// subdirectories included, and links skipped.
func TestSCPDirectoryRoundTrip(t *testing.T) {
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "nested", "deeper"), 0o755))
	must(os.MkdirAll(filepath.Join(src, "empty"), 0o755))
	must(os.WriteFile(filepath.Join(src, "top.txt"), []byte("top"), 0o644))
	must(os.WriteFile(filepath.Join(src, "nested", "deeper", "model.bin"), []byte("weights"), 0o600))
	must(os.Symlink("/etc/passwd", filepath.Join(src, "link")))

	dst := filepath.Join(t.TempDir(), "out")
	sinkErr, sourceErr := scpPair(func(r *bufio.Reader, w io.Writer) error {
		if err := readSCPAck(r); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "D0755 0 msas\n"); err != nil {
			return err
		}
		if err := readSCPAck(r); err != nil {
			return err
		}
		if err := sendSCPDirEntries(r, w, src); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "E\n"); err != nil {
			return err
		}
		return readSCPAck(r)
	}, func(r *bufio.Reader, w io.Writer) error { return receiveSCPDir(r, w, dst) })
	if sinkErr != nil || sourceErr != nil {
		t.Fatalf("sink: %v, source: %v", sinkErr, sourceErr)
	}

	for path, want := range map[string]string{"top.txt": "top", "nested/deeper/model.bin": "weights"} {
		got, err := os.ReadFile(filepath.Join(dst, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	if info, err := os.Stat(filepath.Join(dst, "empty")); err != nil || !info.IsDir() {
		t.Errorf("empty directory not recreated: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "link")); err == nil {
		t.Error("link was copied")
	}
}

// A name from the remote that would leave the destination is refused before anything
// is written for it.
func TestReceiveSCPDirRefusesEscapingNames(t *testing.T) {
	for _, header := range []string{"C0644 1 ../escaped.txt", "D0755 0 ..", "C0644 1 a/b"} {
		parent := t.TempDir()
		sinkErr, _ := scpPair(func(r *bufio.Reader, w io.Writer) error {
			if err := readSCPAck(r); err != nil {
				return err
			}
			fmt.Fprint(w, "D0755 0 top\n")
			if err := readSCPAck(r); err != nil {
				return err
			}
			fmt.Fprint(w, header+"\n")
			return nil
		}, func(r *bufio.Reader, w io.Writer) error { return receiveSCPDir(r, w, filepath.Join(parent, "out")) })
		if sinkErr == nil {
			t.Errorf("%q was accepted", header)
		}
		if _, err := os.Stat(filepath.Join(parent, "escaped.txt")); err == nil {
			t.Errorf("%q wrote outside the destination", header)
		}
	}
}

// Downloading a path that turns out to be a file fails rather than writing it.
func TestReceiveSCPDirRefusesFile(t *testing.T) {
	sinkErr, _ := scpPair(func(r *bufio.Reader, w io.Writer) error {
		if err := readSCPAck(r); err != nil {
			return err
		}
		fmt.Fprint(w, "C0644 1 file.txt\n")
		return nil
	}, func(r *bufio.Reader, w io.Writer) error { return receiveSCPDir(r, w, t.TempDir()) })
	if sinkErr == nil {
		t.Error("a file was accepted as a directory")
	}
}

// Against OpenSSH's own scp, run locally as the remote end would run it: a directory
// uploaded with sendSCPDirEntries (scp -r -t) and downloaded again with receiveSCPDir
// (scp -r -f) comes back the same.
func TestSCPDirectoryAgainstOpenSSH(t *testing.T) {
	scp, err := exec.LookPath("scp")
	if err != nil {
		t.Skip("scp is not installed")
	}
	run := func(args []string, drive func(r *bufio.Reader, w io.Writer) error) {
		t.Helper()
		cmd := exec.Command(scp, args...)
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		derr := drive(bufio.NewReader(stdout), stdin)
		stdin.Close()
		werr := cmd.Wait()
		if derr != nil || werr != nil {
			t.Fatalf("scp %v: drive: %v, exit: %v, stderr: %s", args, derr, werr, stderr.String())
		}
	}

	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "msas", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(src, "top.txt"), []byte("top"), 0o644)
	os.WriteFile(filepath.Join(src, "msas", "a", "x.a3m"), []byte("alignment"), 0o644)

	remote := filepath.Join(t.TempDir(), "remote")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	run([]string{"-r", "-t", remote}, func(r *bufio.Reader, w io.Writer) error {
		if err := readSCPAck(r); err != nil {
			return err
		}
		return sendSCPDirEntries(r, w, src)
	})
	back := filepath.Join(t.TempDir(), "back")
	run([]string{"-r", "-f", remote}, func(r *bufio.Reader, w io.Writer) error { return receiveSCPDir(r, w, back) })

	for path, want := range map[string]string{"top.txt": "top", "msas/a/x.a3m": "alignment"} {
		for _, root := range []string{remote, back} {
			got, err := os.ReadFile(filepath.Join(root, path))
			if err != nil || string(got) != want {
				t.Errorf("%s/%s = %q, %v; want %q", root, path, got, err, want)
			}
		}
	}
}

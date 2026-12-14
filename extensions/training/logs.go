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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	computerepo "github.com/apache/airavata/api/compute/repository"
	procmodel "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/ssh"
)

// LogStream names one of the two files Slurm writes a job's output to. The submission
// script directs them to stdout.txt and stderr.txt in the process's working directory
// (see internal/orchestration/tasks/batch/slurm.go).
type LogStream string

const (
	LogStdout LogStream = "stdout"
	LogStderr LogStream = "stderr"
)

// ParseLogStream reads a stream name from a request path.
func ParseLogStream(s string) (LogStream, bool) {
	switch LogStream(s) {
	case LogStdout, LogStderr:
		return LogStream(s), true
	}
	return "", false
}

// FileName is the file the stream is written to, inside the working directory.
func (s LogStream) FileName() string { return string(s) + ".txt" }

const (
	// DefaultLogChunk is how much of a log one read returns when the caller sets no limit.
	DefaultLogChunk int64 = 64 << 10
	// MaxLogChunk caps one read; a caller wanting the whole file downloads it.
	MaxLogChunk int64 = 1 << 20
)

// LogTarget is the log file of one attempt's job.
type LogTarget struct {
	Process *procmodel.Process
	Stream  LogStream
}

// LogChunk is one read of a log file.
type LogChunk struct {
	// Path is the file on the cluster.
	Path string
	// Exists is false until the job starts and Slurm creates the file.
	Exists bool
	// Size is the file's size in bytes when it was read.
	Size int64
	// Offset is where Data starts, NextOffset where the next read should.
	Offset, NextOffset int64
	Data               string
}

// LogSource reads the log files of a job on its cluster.
type LogSource interface {
	// Read returns up to limit bytes of the log from offset, or its last limit bytes
	// when offset is negative.
	Read(ctx context.Context, target LogTarget, offset, limit int64) (*LogChunk, error)
	// Copy writes the whole log to w as it is read.
	Copy(ctx context.Context, target LogTarget, w io.Writer) error
	// Path is where the log is on the cluster.
	Path(ctx context.Context, target LogTarget) (string, error)
}

// ErrNoLogs is returned for a process whose job never reached the scheduler, so it has
// no log files to read.
var ErrNoLogs = errors.New("the job was never submitted, so it has no logs")

// SSHLogSource reads job logs over SSH, under the cluster login the job was submitted
// with.
type SSHLogSource struct {
	clusterConfigs *computerepo.SlurmClusterConfigRepository
	submissions    *processrepo.JobSubmissionTaskRepository
	sshContext     *ssh.GlobalSSHContext
}

// NewSSHLogSource returns a log source reading over SSH.
func NewSSHLogSource(clusterConfigs *computerepo.SlurmClusterConfigRepository,
	submissions *processrepo.JobSubmissionTaskRepository, sshContext *ssh.GlobalSSHContext) *SSHLogSource {
	return &SSHLogSource{clusterConfigs: clusterConfigs, submissions: submissions, sshContext: sshContext}
}

// Path implements LogSource: the stream's file in the directory the job was submitted
// from, which is the working directory its submission task records.
func (l *SSHLogSource) Path(ctx context.Context, target LogTarget) (string, error) {
	tasks, err := l.submissions.FindByProcessID(ctx, target.Process.ID)
	if err != nil {
		return "", err
	}
	for _, t := range tasks {
		if t.WorkingDir != nil && strings.TrimSpace(*t.WorkingDir) != "" {
			return path.Join(strings.TrimSpace(*t.WorkingDir), target.Stream.FileName()), nil
		}
	}
	return "", ErrNoLogs
}

// logMarker introduces the line the read command reports the file's size and the
// offset it read from on. A login shell may print a banner first; the marker is what
// tells the report from it.
const logMarker = "AIRAVATA-LOG"

// Read implements LogSource.
func (l *SSHLogSource) Read(ctx context.Context, target LogTarget, offset, limit int64) (*LogChunk, error) {
	file, err := l.Path(ctx, target)
	if err != nil {
		return nil, err
	}
	dial, err := l.dialConfig(ctx, target.Process)
	if err != nil {
		return nil, err
	}
	stdout, _, err := ssh.RunSSHCommand(ctx, *dial, l.sshContext, readLogCommand(file, offset, limit),
		fmt.Sprintf("ssh read %s", file))
	if err != nil {
		return nil, err
	}
	return parseLogRead(file, stdout, limit)
}

// Copy implements LogSource.
func (l *SSHLogSource) Copy(ctx context.Context, target LogTarget, w io.Writer) error {
	file, err := l.Path(ctx, target)
	if err != nil {
		return err
	}
	dial, err := l.dialConfig(ctx, target.Process)
	if err != nil {
		return err
	}
	_, err = ssh.StreamSSHCommand(ctx, *dial, l.sshContext, "cat -- "+ssh.ShellQuote(file),
		fmt.Sprintf("ssh cat %s", file), w)
	return err
}

func (l *SSHLogSource) dialConfig(ctx context.Context, proc *procmodel.Process) (*ssh.SSHDialConfig, error) {
	if proc.BatchProcess == nil || proc.OwnerID == nil {
		return nil, ErrNoLogs
	}
	config, err := l.clusterConfigs.FindByID(ctx, proc.BatchProcess.SlurmClusterConfigID)
	if err != nil {
		return nil, err
	}
	if config.SlurmCluster == nil || config.SSHCredential == nil {
		return nil, fmt.Errorf("Slurm cluster config %s is missing the cluster or key reading a log needs", config.ID)
	}
	port := config.SlurmCluster.HeadnodePort
	if port == 0 {
		port = 22
	}
	dial := ssh.NewSSHDialConfig(config.SlurmCluster.HeadnodeHost, port, config.LoginUser, *config.SSHCredential, *proc.OwnerID)
	return &dial, nil
}

// readLogCommand is the shell that reads one chunk of a log: a marker line carrying the
// file's size and the offset read from (size -1 when there is no file yet), then the
// bytes. A negative offset reads the last limit bytes; one past the end, as after the
// file was truncated, reads nothing from its end.
func readLogCommand(file string, offset, limit int64) string {
	return fmt.Sprintf(`f=%s; L=%d; O=%d
if [ ! -e "$f" ]; then echo "%s -1 0"; exit 0; fi
s=$(wc -c < "$f" | tr -d ' ')
if [ "$O" -lt 0 ]; then if [ "$s" -gt "$L" ]; then o=$((s - L)); else o=0; fi
elif [ "$O" -gt "$s" ]; then o=$s; else o=$O; fi
echo "%s $s $o"
tail -c +$((o + 1)) "$f" | head -c "$L"`, ssh.ShellQuote(file), limit, offset, logMarker, logMarker)
}

var logMarkerLine = regexp.MustCompile(`(?m)^` + logMarker + ` (-?\d+) (\d+)\n`)

// parseLogRead reads what readLogCommand printed. The chunk is cut back to whole UTF-8
// characters at either end — a read that starts or stops inside one would otherwise
// show a replacement character — and its offsets move with the cut, so the bytes left
// off are read next time rather than lost.
func parseLogRead(file, out string, limit int64) (*LogChunk, error) {
	loc := logMarkerLine.FindStringSubmatchIndex(out)
	if loc == nil {
		return nil, fmt.Errorf("reading %s: the cluster returned no log header", file)
	}
	size, _ := strconv.ParseInt(out[loc[2]:loc[3]], 10, 64)
	offset, _ := strconv.ParseInt(out[loc[4]:loc[5]], 10, 64)
	chunk := &LogChunk{Path: file, Exists: size >= 0, Offset: offset, NextOffset: offset}
	if !chunk.Exists {
		chunk.Size, chunk.Offset, chunk.NextOffset = 0, 0, 0
		return chunk, nil
	}
	chunk.Size = size

	data := []byte(out[loc[1]:])
	if int64(len(data)) > limit {
		data = data[:limit]
	}
	// A leading continuation byte means the read began inside a character.
	for len(data) > 0 && !utf8.RuneStart(data[0]) {
		data = data[1:]
		chunk.Offset++
	}
	end := len(data)
	// Back off a trailing character that is incomplete; a complete one, or bytes that
	// are not UTF-8 at all, are kept.
	for i := 1; i <= utf8.UTFMax && i <= len(data); i++ {
		if utf8.RuneStart(data[len(data)-i]) {
			if !utf8.FullRune(data[len(data)-i:]) {
				end = len(data) - i
			}
			break
		}
	}
	data = data[:end]
	chunk.NextOffset = chunk.Offset + int64(len(data))
	chunk.Data = string(bytes.ToValidUTF8(data, []byte("�")))
	return chunk, nil
}

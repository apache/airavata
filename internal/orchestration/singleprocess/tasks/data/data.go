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

// Package data holds the task that stages a file between two storages, either of which
// may be a cluster reached over SSH.
package data

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"github.com/google/uuid"
	"path/filepath"

	computerepo "github.com/apache/airavata/api/compute/repository"
	datamodel "github.com/apache/airavata/api/data/model"
	datastorerepo "github.com/apache/airavata/api/data/repository"
	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	ssh "github.com/apache/airavata/internal/ssh"
)

// Tasks carries out the data staging tasks of a process. Its methods are workflow
// activities.
type Tasks struct {
	processes           *processrepo.ProcessRepository
	dataStagingTasks    *processrepo.DataStagingTaskRepository
	dataProducts        *datastorerepo.DataProductRepository
	scpStorages         *datastorerepo.SCPDataStorageRepository
	airavataStorages    *datastorerepo.AiravataDataStorageRepository
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository
	sshContext          *ssh.GlobalSSHContext
	tracker             *execution.TaskTracker
}

// New returns the data staging tasks over the given repositories.
func New(processes *processrepo.ProcessRepository,
	dataStagingTasks *processrepo.DataStagingTaskRepository,
	dataProducts *datastorerepo.DataProductRepository,
	scpStorages *datastorerepo.SCPDataStorageRepository,
	airavataStorages *datastorerepo.AiravataDataStorageRepository,
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository,
	sshContext *ssh.GlobalSSHContext,
	tracker *execution.TaskTracker,
) *Tasks {
	return &Tasks{
		processes:           processes,
		dataStagingTasks:    dataStagingTasks,
		dataProducts:        dataProducts,
		scpStorages:         scpStorages,
		airavataStorages:    airavataStorages,
		slurmClusterConfigs: slurmClusterConfigs,
		sshContext:          sshContext,
		tracker:             tracker,
	}
}

// CopyData stages one file or directory between the task's two storages, recording the task's status
// as it goes.
func (a *Tasks) CopyData(ctx context.Context, executionContext *execution.Context, processId string, dataStagingTaskId string) (*execution.Context, error) {
	return a.tracker.Track(ctx, processId, dataStagingTaskId, model.TaskTypeDataStaging, executionContext, func() (*execution.Context, error) {
		return a.copyData(ctx, executionContext, processId, dataStagingTaskId)
	})
}

func (a *Tasks) copyData(ctx context.Context, executionContext *execution.Context, processId string, dataStagingTaskId string) (*execution.Context, error) {

	process, err := execution.FindBatchProcess(ctx, a.processes, processId)
	if err != nil {
		slog.Error("Failed to retrieve process for submitting batch job", "taskId", dataStagingTaskId, "processId", processId, "error", err)
		return nil, err
	}

	dataStagingTask, err := a.dataStagingTasks.FindByIDAndProcessID(ctx, dataStagingTaskId, processId)
	if err != nil {
		return nil, err
	}
	slog.Info("Starting data staging task", "taskId", dataStagingTaskId, "processId", processId)

	// A file tracked in place has a data product registered at the very path the job
	// wrote it to, so there is nothing to copy. All that is left is to check the job
	// really produced it, and to drop the product if it did not.
	if t := dataStagingTask; *t.SourceDataStorageType == datamodel.DataStorageTypeHPC &&
		*t.DestinationDataStorageType == datamodel.DataStorageTypeHPC &&
		*t.SourceDataStorageID == *t.DestinationDataStorageID && *t.SourcePath == *t.DestinationPath {
		s, err := a.slurmClusterConfigs.FindByID(ctx, *t.SourceDataStorageID)
		if err != nil {
			return nil, err
		}
		dialConfig := ssh.NewSSHDialConfig(s.SlurmCluster.HeadnodeHost, s.SlurmCluster.HeadnodePort, s.LoginUser, *s.SSHCredential, *process.OwnerID)
		// The answer is printed rather than left to the exit status, so that a failed
		// connection is retried instead of being taken for a missing file.
		out, _, err := ssh.RunSSHCommand(ctx, dialConfig, a.sshContext,
			"test -e "+ssh.ShellQuote(*t.SourcePath)+" && echo found || echo missing", "ssh stat "+*t.SourcePath)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(out) == "missing" {
			slog.Warn("Output tracked in place was not produced; removing its data product", "taskId", t.ID, "processId", processId, "path", *t.SourcePath)
			if err := a.dataProducts.DeleteByLocation(ctx, *t.SourceDataStorageID, datamodel.DataStorageTypeHPC, *t.SourcePath); err != nil {
				return nil, err
			}
		}
		return executionContext, nil
	}

	localTempDataPath := "/tmp/" + dataStagingTask.ID + "-" + uuid.New().String()
	defer os.RemoveAll(localTempDataPath) // Make sure to clean up the temporary data path after the function completes

	if *dataStagingTask.SourceDataStorageType == datamodel.DataStorageTypeSCP {

		s, err := a.scpStorages.FindByID(ctx, *dataStagingTask.SourceDataStorageID)
		if err != nil {
			return nil, err
		}

		dialConfig := ssh.NewSSHDialConfig(
			*s.HostName,
			*s.Port,
			*s.LoginUser,
			*s.SSHCredential,
			*process.OwnerID,
		)

		err = download(ctx, dialConfig, a.sshContext, dataStagingTask.IsDirectory, *dataStagingTask.SourcePath, localTempDataPath)
		if err != nil {
			slog.Error("Failed to download file through SCP", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"sourcePath", *dataStagingTask.SourcePath, "destinationPath", localTempDataPath, "error", err)
			return nil, err
		}
		slog.Info("Successfully downloaded file through SCP", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
			"sourcePath", *dataStagingTask.SourcePath, "destinationPath", localTempDataPath)
	}

	// An Airavata storage is a directory on this host, so the file is copied rather
	// than downloaded. It is copied, not used in place, because the staging copy is
	// removed when the task ends.
	if *dataStagingTask.SourceDataStorageType == datamodel.DataStorageTypeAiravata {
		source, err := a.resolveAiravataPath(ctx, *dataStagingTask.SourceDataStorageID, *dataStagingTask.SourcePath)
		if err != nil {
			return nil, err
		}
		if err := copyLocal(dataStagingTask.IsDirectory, source, localTempDataPath); err != nil {
			slog.Error("Failed to read file from Airavata storage", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"sourcePath", *dataStagingTask.SourcePath, "error", err)
			return nil, err
		}
		slog.Info("Successfully read file from Airavata storage", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
			"sourcePath", *dataStagingTask.SourcePath)
	}

	if *dataStagingTask.SourceDataStorageType == datamodel.DataStorageTypeHPC {
		s, err := a.slurmClusterConfigs.FindByID(ctx, *dataStagingTask.SourceDataStorageID)
		if err != nil {
			return nil, err
		}

		dialConfig := ssh.NewSSHDialConfig(
			s.SlurmCluster.HeadnodeHost,
			s.SlurmCluster.HeadnodePort,
			s.LoginUser,
			*s.SSHCredential,
			*process.OwnerID,
		)

		err = download(ctx, dialConfig, a.sshContext, dataStagingTask.IsDirectory, *dataStagingTask.SourcePath, localTempDataPath)
		if err != nil {
			slog.Error("Failed to download file from HPC", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"sourcePath", *dataStagingTask.SourcePath, "destinationPath", localTempDataPath, "error", err)
			return nil, err
		}
		slog.Info("Successfully downloaded file from HPC", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
			"sourcePath", *dataStagingTask.SourcePath, "destinationPath", localTempDataPath)
	}

	if *dataStagingTask.DestinationDataStorageType == datamodel.DataStorageTypeSCP {
		s, err := a.scpStorages.FindByID(ctx, *dataStagingTask.DestinationDataStorageID)
		if err != nil {
			return nil, err
		}

		dialConfig := ssh.NewSSHDialConfig(
			*s.HostName,
			*s.Port,
			*s.LoginUser,
			*s.SSHCredential,
			*process.OwnerID,
		)

		// Ensure the destination directory exists before attempting the SCP upload.
		if err := ssh.CreateDirectorySSH(ctx, dialConfig, a.sshContext, filepath.Dir(*dataStagingTask.DestinationPath)); err != nil {
			slog.Error("Failed to create destination directory through SSH", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"destinationDirectory", filepath.Dir(*dataStagingTask.DestinationPath), "error", err)
			return nil, err
		}

		err = upload(ctx, dialConfig, a.sshContext, dataStagingTask.IsDirectory, localTempDataPath, *dataStagingTask.DestinationPath)
		if err != nil {
			slog.Error("Failed to upload file through SCP", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"sourcePath", localTempDataPath, "destinationPath", *dataStagingTask.DestinationPath, "error", err)
			return nil, err
		}
		slog.Info("Successfully uploaded file through SCP", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
			"sourcePath", localTempDataPath, "destinationPath", *dataStagingTask.DestinationPath)

	}

	if *dataStagingTask.DestinationDataStorageType == datamodel.DataStorageTypeAiravata {
		destination, err := a.resolveAiravataPath(ctx, *dataStagingTask.DestinationDataStorageID, *dataStagingTask.DestinationPath)
		if err != nil {
			return nil, err
		}
		if err := copyLocal(dataStagingTask.IsDirectory, localTempDataPath, destination); err != nil {
			slog.Error("Failed to write file to Airavata storage", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"destinationPath", *dataStagingTask.DestinationPath, "error", err)
			return nil, err
		}
		slog.Info("Successfully wrote file to Airavata storage", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
			"destinationPath", *dataStagingTask.DestinationPath)
	}

	if *dataStagingTask.DestinationDataStorageType == datamodel.DataStorageTypeHPC {
		s, err := a.slurmClusterConfigs.FindByID(ctx, *dataStagingTask.DestinationDataStorageID)
		if err != nil {
			return nil, err
		}

		// Ensure the destination directory exists before attempting the SCP upload.
		dialConfig := ssh.NewSSHDialConfig(
			s.SlurmCluster.HeadnodeHost,
			s.SlurmCluster.HeadnodePort,
			s.LoginUser,
			*s.SSHCredential,
			*process.OwnerID,
		)
		if err := ssh.CreateDirectorySSH(ctx, dialConfig, a.sshContext, filepath.Dir(*dataStagingTask.DestinationPath)); err != nil {
			slog.Error("Failed to create destination directory on HPC through SSH", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"destinationDirectory", filepath.Dir(*dataStagingTask.DestinationPath), "error", err)
			return nil, err
		}

		err = upload(ctx, dialConfig, a.sshContext, dataStagingTask.IsDirectory, localTempDataPath, *dataStagingTask.DestinationPath)
		if err != nil {
			slog.Error("Failed to upload file to HPC", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
				"sourcePath", localTempDataPath, "destinationPath", *dataStagingTask.DestinationPath, "error", err)
			return nil, err
		}
		slog.Info("Successfully uploaded file to HPC", "taskId", dataStagingTask.ID, "processId", *dataStagingTask.ProcessID,
			"sourcePath", localTempDataPath, "destinationPath", *dataStagingTask.DestinationPath)
	}

	return executionContext, nil
}

// resolveAiravataPath turns a path on an Airavata storage into the file on this host.
func (a *Tasks) resolveAiravataPath(ctx context.Context, storageID, path string) (string, error) {
	storage, err := a.airavataStorages.FindByID(ctx, storageID)
	if err != nil {
		return "", fmt.Errorf("finding Airavata data storage %s: %w", storageID, err)
	}
	return storage.Resolve(path)
}

// download copies a remote file or directory to localPath.
func download(ctx context.Context, dc ssh.SSHDialConfig, sc *ssh.GlobalSSHContext, isDir bool, remotePath, localPath string) error {
	if isDir {
		return ssh.DownloadDirectoryFromSCP(ctx, dc, sc, remotePath, localPath)
	}
	return ssh.DownloadFileFromSCP(ctx, dc, sc, remotePath, localPath)
}

// upload copies a local file or directory to remotePath.
func upload(ctx context.Context, dc ssh.SSHDialConfig, sc *ssh.GlobalSSHContext, isDir bool, localPath, remotePath string) error {
	if isDir {
		return ssh.UploadDirectoryToSCP(ctx, dc, sc, localPath, remotePath)
	}
	return ssh.UploadFileToSCP(ctx, dc, sc, localPath, remotePath)
}

// copyLocal copies a file or directory on this host. A directory's regular files and
// subdirectories are copied into dst; links and other special files are skipped.
func copyLocal(isDir bool, src, dst string) error {
	if !isDir {
		return copyLocalFile(src, dst)
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		case d.Type().IsRegular():
			return copyLocalFile(path, filepath.Join(dst, rel))
		}
		return nil
	})
}

// copyLocalFile copies src to dst on this host, creating dst's directory if need be.
// It writes beside dst and renames into place, so a failed copy leaves no partial file.
func copyLocalFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".staging-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

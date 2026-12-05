package ssh

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Copies a single remote file to localPath over SSH
func DownloadFileFromSCP(ctx context.Context, dialConfig SSHDialConfig, sshContext *GlobalSSHContext, remotePath string, localPath string) error {
	target := fmt.Sprintf("scp download %s@%s:%s", dialConfig.sshUsername, dialConfig.host, remotePath)

	t, err := intializeScpSession(ctx, dialConfig, sshContext, "-f", remotePath, target)
	if err != nil {
		return err
	}
	defer t.close()

	if err := receiveSCPFile(t.stdout, t.stdin, localPath); err != nil {
		return t.fail(err)
	}
	if err := t.finish(); err != nil {
		return err
	}

	slog.Info("Downloaded file over SCP", "host", dialConfig.host, "remotePath", remotePath, "localPath", localPath)
	return nil
}

// Uploads a single local file to a remote endpoint
func UploadFileToSCP(ctx context.Context, dialConfig SSHDialConfig, sshContext *GlobalSSHContext, localPath string, remotePath string) error {
	target := fmt.Sprintf("scp upload %s@%s:%s", dialConfig.sshUsername, dialConfig.host, remotePath)

	// Validate the local file before attempting the SCP upload.
	file, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s: %s is a directory: recursive scp upload is not supported", target, localPath)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: %s is not a regular file, so the size it would announce cannot be trusted", target, localPath)
	}

	t, err := intializeScpSession(ctx, dialConfig, sshContext, "-t", remotePath, target)
	if err != nil {
		return err
	}
	defer t.close()

	if err := sendSCPFile(t.stdout, t.stdin, file, filepath.Base(localPath), info.Mode().Perm(), info.Size()); err != nil {
		return t.fail(err)
	}
	if err := t.finish(); err != nil {
		return err
	}

	slog.Info("Uploaded file over SCP", "host", dialConfig.host, "localPath", localPath, "remotePath", remotePath)
	return nil
}

// Creates remotePath on the host, including any missing parent directories, and does
// nothing if it is already there.
func CreateDirectorySSH(ctx context.Context, dialConfig SSHDialConfig, sshContext *GlobalSSHContext, remotePath string) error {
	target := fmt.Sprintf("ssh mkdir %s@%s:%s", dialConfig.sshUsername, dialConfig.host, remotePath)

	if strings.TrimSpace(remotePath) == "" {
		return fmt.Errorf("%s: no remote directory was named", target)
	}

	if _, _, err := RunSSHCommand(ctx, dialConfig, sshContext, "mkdir -p "+ShellQuote(remotePath), target); err != nil {
		return err
	}

	slog.Info("Created directory over SSH", "host", dialConfig.host, "remotePath", remotePath)
	return nil
}

// Reads the mode, size and name a remote scp announces for a single remote file,
// without transferring its contents.
func GetSCPFileMetadata(ctx context.Context, dialConfig SSHDialConfig, sshContext *GlobalSSHContext, remotePath string) (*FileMetadata, error) {
	target := fmt.Sprintf("scp stat %s@%s:%s", dialConfig.sshUsername, dialConfig.host, remotePath)

	t, err := intializeScpSession(ctx, dialConfig, sshContext, "-f", remotePath, target)
	if err != nil {
		return nil, err
	}
	defer t.close()

	// The opening acknowledgement invites the header, and nothing beyond it.
	if err := scpAck(t.stdin); err != nil {
		return nil, t.fail(err)
	}
	msg, err := readSCPMessage(t.stdout)
	if err != nil {
		return nil, t.fail(err)
	}
	if msg[0] != 'C' {
		return nil, t.fail(fmt.Errorf("remote path is not a plain file: scp announced %q", msg))
	}
	mode, size, name, err := parseSCPFileHeader(msg)
	if err != nil {
		return nil, t.fail(err)
	}

	// Path carries the name scp announced, which is the remote basename rather than
	// the path asked about.
	return &FileMetadata{
		Path: name,
		Size: size,
		Mode: mode,
	}, nil
}

// DownloadDirectorySSH copies the remote directory remotePath, with everything under
// it, to localPath. It is streamed as a tar archive, which the scp code here does not
// do for directories.
func DownloadDirectorySSH(ctx context.Context, dialConfig SSHDialConfig, sshContext *GlobalSSHContext, remotePath, localPath string) error {
	target := fmt.Sprintf("ssh tar download %s@%s:%s", dialConfig.sshUsername, dialConfig.host, remotePath)
	pr, pw := io.Pipe()
	extracted := make(chan error, 1)
	go func() {
		err := ExtractTar(pr, localPath)
		pr.CloseWithError(err) // unblocks the session if extraction stopped early
		extracted <- err
	}()
	_, err := runSSHSession(ctx, dialConfig, sshContext, "tar -C "+ShellQuote(remotePath)+" -cf - .", target, nil, pw)
	pw.CloseWithError(err)
	if xerr := <-extracted; err == nil && xerr != nil {
		err = fmt.Errorf("%s: %w", target, xerr)
	}
	if err == nil {
		slog.Info("Downloaded directory over SSH", "host", dialConfig.host, "remotePath", remotePath, "localPath", localPath)
	}
	return err
}

// UploadDirectorySSH copies the local directory localPath, with everything under it,
// into remotePath, creating it if need be, as a tar archive streamed over SSH.
func UploadDirectorySSH(ctx context.Context, dialConfig SSHDialConfig, sshContext *GlobalSSHContext, localPath, remotePath string) error {
	target := fmt.Sprintf("ssh tar upload %s@%s:%s", dialConfig.sshUsername, dialConfig.host, remotePath)
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(WriteTar(localPath, pw)) }()
	q := ShellQuote(remotePath)
	_, err := runSSHSession(ctx, dialConfig, sshContext, "mkdir -p "+q+" && tar -C "+q+" -xf -", target, pr, io.Discard)
	pr.CloseWithError(err) // stops the writer if the session ended first
	if err == nil {
		slog.Info("Uploaded directory over SSH", "host", dialConfig.host, "localPath", localPath, "remotePath", remotePath)
	}
	return err
}

// WriteTar writes the regular files and directories under dir to w as a tar archive,
// with paths relative to dir. Other entries, such as links, are left out.
func WriteTar(dir string, w io.Writer) error {
	tw := tar.NewWriter(w)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir || !(d.IsDir() || d.Type().IsRegular()) {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil || d.IsDir() {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// ExtractTar unpacks the regular files and directories of a tar archive into dir,
// creating it. An entry that would land outside dir is refused; other entry types,
// such as links, are skipped.
func ExtractTar(r io.Reader, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		if name == "." {
			continue
		}
		if !filepath.IsLocal(name) {
			return fmt.Errorf("archive entry %q is outside the destination", hdr.Name)
		}
		path := filepath.Join(dir, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(path, 0o700)
		case tar.TypeReg:
			err = writeLocalFile(tr, path, hdr.FileInfo().Mode().Perm(), hdr.Size)
		}
		if err != nil {
			return err
		}
	}
}

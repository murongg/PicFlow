package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"crypto/rand"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func sftpAddress(p provider) (*url.URL, error) {
	u, err := url.Parse(p.endpoint)
	if err != nil || u.Scheme != "sftp" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, errHostConfig
	}
	return u, nil
}

func validateSFTP(p provider, cred credentials) error {
	if _, err := sftpAddress(p); err != nil {
		return err
	}
	if _, err := httpAddress(p.domain); err != nil {
		return err
	}
	if cred.access == "" || cred.secret == "" || !strings.HasPrefix(p.region, "SHA256:") || len(p.region) != 50 {
		return errHostConfig
	}
	return nil
}

func withSFTP(ctx context.Context, p provider, cred credentials, action func(*sftp.Client, string) error) error {
	u, _ := sftpAddress(p)
	port := u.Port()
	if port == "" {
		port = "22"
	}
	addr := net.JoinHostPort(u.Hostname(), port)
	conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn = sftpConnection(ctx, conn)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	cfg := &ssh.ClientConfig{
		User: cred.access, Auth: []ssh.AuthMethod{ssh.Password(cred.secret)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != p.region {
				return errors.New("SSH host fingerprint does not match")
			}
			return nil
		},
	}
	secured, channels, requests, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		return err
	}
	client := ssh.NewClient(secured, channels, requests)
	defer client.Close()
	files, err := sftp.NewClient(client)
	if err != nil {
		return err
	}
	defer files.Close()
	return action(files, path.Clean(u.Path))
}

// A scan has no overall deadline. Bound each SSH read and write so a stalled server still releases the session.
type sftpScanConn struct{ net.Conn }

func (c sftpScanConn) Read(p []byte) (int, error) {
	if err := c.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
		return 0, err
	}
	return c.Conn.Read(p)
}

func (c sftpScanConn) Write(p []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}

func sftpConnection(ctx context.Context, conn net.Conn) net.Conn {
	limit, ok := ctx.Deadline()
	if !ok {
		return sftpScanConn{conn}
	}
	deadline := time.Now().Add(time.Minute)
	if limit.Before(deadline) {
		deadline = limit
	}
	_ = conn.SetDeadline(deadline)
	return conn
}

func testSFTP(ctx context.Context, p provider, cred credentials) error {
	return withSFTP(ctx, p, cred, func(c *sftp.Client, directory string) error {
		_, err := c.ReadDir(directory)
		return err
	})
}

func sftpUpload(ctx context.Context, p provider, cred credentials, img preparedImage) error {
	return withSFTP(ctx, p, cred, func(c *sftp.Client, directory string) error {
		dest := path.Join(directory, img.key)
		if err := c.MkdirAll(path.Dir(dest)); err != nil {
			return err
		}
		tmp := path.Join(path.Dir(dest), ".picflow-"+rand.Text()+".tmp")
		f, err := c.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY)
		if err != nil {
			return err
		}
		defer c.Remove(tmp)
		_, err = io.Copy(f, bytes.NewReader(img.data))
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if _, ok := c.HasExtension("posix-rename@openssh.com"); ok {
			return c.PosixRename(tmp, dest)
		}
		return c.Rename(tmp, dest)
	})
}

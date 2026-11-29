package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
)

func objectUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	if host.backend == "minio" && host.bucket != "" {
		if usage, ok := minioBucketUsage(ctx, client, host, cred); ok {
			return usage, nil
		}
		if err := ctx.Err(); err != nil {
			return hostUsage{}, err
		}
	}
	bucket := cloudBucket{client: client, host: host, cred: cred}
	query := url.Values{"list-type": {"2"}, "max-keys": {"1000"}}
	tokenParam := "continuation-token"
	if host.backend == "cos" {
		query.Del("list-type")
		tokenParam = "marker"
	} else {
		// S3 keys may contain bytes that XML 1.0 cannot represent. The continuation token is opaque.
		query.Set("encoding-type", "url")
	}
	usage := hostUsage{label: "usageObjects"}
	seen := make(map[string]bool)
	for {
		var response *http.Response
		var err error
		if host.backend == "cos" {
			response, err = cosUsagePage(ctx, client, host, cred, query)
		} else {
			response, err = bucket.request(ctx, http.MethodGet, "", query, nil)
		}
		if err != nil {
			return hostUsage{}, err
		}
		var page struct {
			XMLName               xml.Name `xml:"ListBucketResult"`
			IsTruncated           bool
			NextContinuationToken string
			NextMarker            string
			Contents              []struct {
				Key  string
				Size *int64
			}
		}
		err = xml.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&page)
		response.Body.Close()
		if err != nil {
			return hostUsage{}, err
		}
		for _, object := range page.Contents {
			if !addUsageBytes(&usage.used, object.Size) {
				return hostUsage{}, errUsageUnavailable
			}
		}
		if !page.IsTruncated {
			break
		}
		token := page.NextContinuationToken
		if host.backend == "cos" {
			token = page.NextMarker
			if token == "" && len(page.Contents) > 0 {
				token = page.Contents[len(page.Contents)-1].Key
			}
		}
		if token == "" || seen[token] {
			return hostUsage{}, errUsageUnavailable
		}
		seen[token] = true
		query.Set(tokenParam, token)
	}
	return usage, nil
}

func minioBucketUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, bool) {
	base, err := endpointFor(host)
	if err != nil {
		return hostUsage{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("minio/admin/v3/accountinfo").String(), nil)
	if err != nil || signS3Request(ctx, req, host, cred, nil) != nil {
		return hostUsage{}, false
	}
	data, err := sendProviderRequest(client, req)
	var account struct {
		Buckets []struct {
			Name    string
			Size    *int64
			Details struct {
				Quota struct {
					Size, Quota int64
					Type        string `json:"quotatype"`
				}
			}
		}
	}
	if err != nil || json.Unmarshal(data, &account) != nil {
		return hostUsage{}, false
	}
	for _, bucket := range account.Buckets {
		if bucket.Name == host.bucket && bucket.Size != nil && *bucket.Size >= 0 {
			// MinIO enforces quota against scanner usage, which includes historical versions.
			usage := hostUsage{label: "usageStorage", used: *bucket.Size}
			if q := bucket.Details.Quota; q.Type == "hard" {
				usage.limit = q.Size
				if usage.limit <= 0 {
					usage.limit = max(0, q.Quota)
				}
			}
			return usage, true
		}
	}
	return hostUsage{}, false
}

func sftpUsage(ctx context.Context, host provider, cred credentials) (hostUsage, error) {
	if err := validateSFTP(host, cred); err != nil {
		return hostUsage{}, err
	}
	var usage hostUsage
	err := withSFTP(ctx, host, cred, func(client *sftp.Client, directory string) error {
		var err error
		usage, err = sftpClientUsage(ctx, client, directory)
		return err
	})
	return usage, err
}

func sftpClientUsage(ctx context.Context, client *sftp.Client, directory string) (hostUsage, error) {
	if _, ok := client.HasExtension("statvfs@openssh.com"); ok {
		stat, err := client.StatVFS(directory)
		if err == nil {
			return sftpQuota(stat)
		}
		var status *sftp.StatusError
		if !errors.As(err, &status) || status.FxCode() != sftp.ErrSSHFxOpUnsupported {
			return hostUsage{}, err
		}
	}
	return sftpFolderUsage(ctx, client, directory)
}

func sftpFolderUsage(ctx context.Context, client *sftp.Client, directory string) (hostUsage, error) {
	usage := hostUsage{label: "usageFolder"}
	// Opening the configured directory follows a linked root. Recurse only into actual child directories.
	dirs := []string{directory}
	for len(dirs) > 0 {
		dir := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		entries, err := client.ReadDirContext(ctx, dir)
		if err != nil {
			return hostUsage{}, err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, path.Join(dir, entry.Name()))
			} else if entry.Mode().IsRegular() {
				size := entry.Size()
				if !addUsageBytes(&usage.used, &size) {
					return hostUsage{}, errUsageUnavailable
				}
			}
		}
	}
	return usage, nil
}

func sftpQuota(stat *sftp.StatVFS) (hostUsage, error) {
	if stat.Frsize == 0 || stat.Bfree > stat.Blocks || stat.Bavail > stat.Bfree || stat.Blocks > math.MaxInt64/stat.Frsize {
		return hostUsage{}, errUsageUnavailable
	}
	used := (stat.Blocks - stat.Bfree) * stat.Frsize
	// Report the space accessible to this user, excluding reserved blocks.
	limit := used + stat.Bavail*stat.Frsize
	return hostUsage{label: "usageFilesystem", used: int64(used), limit: int64(limit)}, nil
}

func localUsage(ctx context.Context, dir string) (hostUsage, error) {
	if !filepath.IsAbs(dir) {
		return hostUsage{}, errHostConfig
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return hostUsage{}, err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return hostUsage{}, errHostConfig
	}
	usage := hostUsage{label: "usageFolder"}
	err = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		size := info.Size()
		if !addUsageBytes(&usage.used, &size) {
			return errUsageUnavailable
		}
		return nil
	})
	return usage, err
}

func alistUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	base, err := endpointFor(host)
	if err != nil {
		return hostUsage{}, err
	}
	endpoint := base.JoinPath("api/fs/list").String()
	dirs := []string{path.Clean("/" + host.bucket)}
	usage := hostUsage{label: "usageFolder"}
	for len(dirs) > 0 {
		dir := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		seen := make(map[string]bool)
		for page := 1; ; page++ {
			listing, err := alistUsagePage(ctx, client, endpoint, cred.secret, dir, page)
			if err != nil {
				return hostUsage{}, err
			}
			for _, entry := range listing.Content {
				if entry.Name == "" || entry.Name == "." || entry.Name == ".." || strings.ContainsAny(entry.Name, "/\\") || seen[entry.Name] {
					return hostUsage{}, errUsageUnavailable
				}
				seen[entry.Name] = true
				if entry.IsDir {
					dirs = append(dirs, path.Join(dir, entry.Name))
				} else if !addUsageBytes(&usage.used, entry.Size) {
					return hostUsage{}, errUsageUnavailable
				}
			}
			if !listing.more(len(seen)) {
				break
			}
			if len(listing.Content) == 0 {
				return hostUsage{}, errUsageUnavailable
			}
		}
	}
	return usage, nil
}

type alistListing struct {
	Content []struct {
		Name  string
		Size  *int64
		IsDir bool `json:"is_dir"`
	}
	Total         *int
	FilteredTotal *int  `json:"filtered_total"`
	HasMore       *bool `json:"has_more"`
}

func (listing alistListing) more(seen int) bool {
	if listing.HasMore != nil {
		return *listing.HasMore
	}
	if listing.FilteredTotal != nil {
		return seen < *listing.FilteredTotal
	}
	return seen < *listing.Total
}

func alistUsagePage(ctx context.Context, client *http.Client, endpoint, token, dir string, page int) (alistListing, error) {
	body, _ := json.Marshal(struct {
		Path    string `json:"path"`
		Page    int    `json:"page"`
		PerPage int    `json:"per_page"`
	}{dir, page, 200})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return alistListing{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", token)
	raw, err := sendProviderRequest(client, req)
	if err != nil {
		return alistListing{}, err
	}
	var response struct {
		Code int
		Data alistListing
	}
	if json.Unmarshal(raw, &response) != nil {
		return alistListing{}, errUsageUnavailable
	}
	if response.Code >= 400 && response.Code <= 599 {
		return alistListing{}, remoteStatus(response.Code)
	}
	listing := response.Data
	if response.Code != 200 || (listing.Total == nil && listing.FilteredTotal == nil && listing.HasMore == nil) {
		return alistListing{}, errUsageUnavailable
	}
	return listing, nil
}

func addUsageBytes(total *int64, bytes *int64) bool {
	if bytes == nil || *bytes < 0 || *bytes > math.MaxInt64-*total {
		return false
	}
	*total += *bytes
	return true
}

package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// OBS's wildcard TLS certificate covers one DNS label for the bucket.
var obsBucketName = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$")

func obsURL(host provider, key string) (*url.URL, error) {
	base, err := endpointFor(host)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(base.Hostname(), host.bucket+".obs.") {
		base.Host = host.bucket + "." + base.Host
	}
	// The signature and request must use the same RFC 3986 encoding, including literal plus signs.
	encoded := strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
	base.Path, base.RawPath = "/"+key, "/"+strings.ReplaceAll(encoded, "%2F", "/")
	return base, nil
}

func obsRequest(ctx context.Context, client *http.Client, host provider, cred credentials, method, subresource string, img preparedImage) ([]byte, error) {
	target, err := obsURL(host, img.key)
	if err != nil {
		return nil, err
	}
	target.RawQuery = subresource
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(img.data))
	if err != nil {
		return nil, err
	}
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	if img.mime != "" {
		req.Header.Set("Content-Type", img.mime)
	}
	resource := "/" + host.bucket + target.RequestURI()
	mac := hmac.New(sha1.New, []byte(cred.secret))
	io.WriteString(mac, strings.Join([]string{method, "", img.mime, date, resource}, "\n"))
	req.Header.Set("Authorization", "OBS "+cred.access+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return sendProviderRequest(client, req)
}

func obsUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	data, err := obsRequest(ctx, client, host, cred, http.MethodGet, "storageinfo", preparedImage{})
	if err != nil {
		return hostUsage{}, err
	}
	var info struct {
		XMLName            xml.Name `xml:"GetBucketStorageInfoResult"`
		Size, ObjectNumber string
	}
	if xml.Unmarshal(data, &info) != nil {
		return hostUsage{}, errUsageUnavailable
	}
	size, err := strconv.ParseInt(strings.TrimSpace(info.Size), 10, 64)
	if err != nil || size < 0 {
		return hostUsage{}, errUsageUnavailable
	}
	usage := hostUsage{label: "usageStorage", used: size}
	if count, err := strconv.ParseInt(strings.TrimSpace(info.ObjectNumber), 10, 64); err == nil && count >= 0 {
		usage.objects = &count
	}

	// Reading the quota requires a separate permission. Keep the storage statistics if it fails.
	quotaCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err = obsRequest(quotaCtx, client, host, cred, http.MethodGet, "quota", preparedImage{})
	if ctx.Err() == context.Canceled {
		return hostUsage{}, ctx.Err()
	}
	var quota struct {
		XMLName      xml.Name `xml:"Quota"`
		StorageQuota int64
	}
	if err == nil && xml.Unmarshal(data, &quota) == nil && quota.StorageQuota > 0 {
		usage.limit = quota.StorageQuota
	}
	return usage, nil
}

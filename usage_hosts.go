package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
)

var errUsageUnavailable = errors.New("host usage unavailable")

type hostUsage struct {
	label, day  string
	operations  *int64
	used, limit int64
	objects     *int64
	bandwidth   usageAmount[int64]
	credits     usageAmount[float64]
}

type usageAmount[T int64 | float64] struct {
	Used  *T `json:"usage"`
	Limit T  `json:"limit"`
}

func supportsUsage(backend string) bool {
	switch backend {
	case "r2", "qn", "s3", "oss", "cos", "minio", "gh", "up", "see", "imgur", "dav", "sftp", "local", "alist", "lsky", "obs", "cloudinary", "imagekit", "cloudflareimages", "uploadcare":
		return true
	}
	return false
}

func fetchHostUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	switch host.backend {
	case "cloudflareimages", "uploadcare", "imagekit", "obs", "cloudinary":
		if err := validateHost(host, cred); err != nil {
			return hostUsage{}, err
		}
	}
	switch host.backend {
	case "cloudflareimages":
		return cloudflareImagesUsage(ctx, client, host, cred.secret)
	case "uploadcare":
		return uploadcareUsage(ctx, client, host.bucket, cred.access)
	case "imagekit":
		return imageKitUsage(ctx, client, cred.secret)
	case "obs":
		return obsUsage(ctx, client, host, cred)
	case "cloudinary":
		return cloudinaryUsage(ctx, client, host, cred)
	case "s3", "oss", "cos", "minio":
		return objectUsage(ctx, client, host, cred)
	case "up":
		return upyunUsage(ctx, client, host, cred)
	case "dav":
		return webdavUsage(ctx, client, host, cred)
	case "sftp":
		return sftpUsage(ctx, host, cred)
	case "local":
		return localUsage(ctx, host.endpoint)
	case "alist":
		return alistUsage(ctx, client, host, cred)
	case "gh", "see", "lsky", "imgur":
		return apiHostUsage(ctx, client, host, cred)
	}
	return hostUsage{}, errUsageUnavailable
}

func apiHostUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	base, err := endpointFor(host)
	if err != nil {
		return hostUsage{}, err
	}
	route := "api/v1/usage"
	switch host.backend {
	case "gh":
		route = "repos/" + host.bucket
	case "imgur":
		route = "3/credits"
	case "lsky":
		route = "api/v1/profile"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath(route).String(), nil)
	if err != nil {
		return hostUsage{}, err
	}
	setAPIAuth(req, host, cred)
	req.Header.Set("Accept", "application/json")
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return hostUsage{}, err
	}
	switch host.backend {
	case "gh":
		var result struct{ Size json.Number }
		if json.Unmarshal(data, &result) == nil {
			if size, ok := usageBytes(result.Size, 1024); ok {
				return hostUsage{label: "usageRepository", used: size}, nil
			}
		}
	case "see":
		var result struct {
			Code int
			Data struct {
				Used  json.Number `json:"storage_usage_mb"`
				Limit json.Number `json:"storage_usage_limit_mb"`
			}
		}
		if json.Unmarshal(data, &result) == nil && (result.Code == 200 || result.Code == 0) {
			return storageQuota(result.Data.Used, result.Data.Limit, 1<<20)
		}
	case "lsky":
		var result struct {
			Status bool
			Data   struct {
				Used  json.Number `json:"used_capacity"`
				Limit json.Number `json:"capacity"`
			}
		}
		if json.Unmarshal(data, &result) == nil && result.Status {
			return storageQuota(result.Data.Used, result.Data.Limit, 1024)
		}
	case "imgur":
		var result struct {
			Success bool
			Data    struct{ ClientLimit, ClientRemaining *int64 }
		}
		if json.Unmarshal(data, &result) == nil && result.Success && result.Data.ClientLimit != nil && result.Data.ClientRemaining != nil {
			total, remaining := *result.Data.ClientLimit, *result.Data.ClientRemaining
			if total > 0 && remaining >= 0 && remaining <= total {
				return hostUsage{label: "usageCredits", used: total - remaining, limit: total}, nil
			}
		}
	}
	return hostUsage{}, errUsageUnavailable
}

func usageBytes(value json.Number, multiplier float64) (int64, bool) {
	n, err := value.Float64()
	size := math.Round(n * multiplier)
	if err != nil || math.IsNaN(n) || n < 0 || size >= math.MaxInt64 {
		return 0, false
	}
	return int64(size), true
}

func storageQuota(used, limit json.Number, multiplier float64) (hostUsage, error) {
	size, ok := usageBytes(used, multiplier)
	if !ok {
		return hostUsage{}, errUsageUnavailable
	}
	capacity, _ := usageBytes(limit, multiplier)
	return hostUsage{label: "usageStorage", used: size, limit: capacity}, nil
}

func upyunUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	base, err := endpointFor(host)
	if err != nil {
		return hostUsage{}, err
	}
	target := base.JoinPath(host.bucket, "/")
	target.RawQuery = "usage"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return hostUsage{}, err
	}
	signUpyunRequest(req, cred)
	raw, err := sendProviderRequest(client, req)
	if err != nil {
		return hostUsage{}, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || size < 0 {
		return hostUsage{}, errUsageUnavailable
	}
	return hostUsage{label: "usageStorage", used: size}, nil
}

func webdavUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	base, err := endpointFor(host)
	if err != nil {
		return hostUsage{}, err
	}
	body := strings.NewReader(`<propfind xmlns="DAV:"><prop><quota-used-bytes/><quota-available-bytes/></prop></propfind>`)
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", base.String(), body)
	if err != nil {
		return hostUsage{}, err
	}
	req.Header.Set("Depth", "0")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	setStorageAuth(req, cred)
	raw, err := sendProviderRequest(client, req)
	if err != nil {
		return hostUsage{}, err
	}
	var response struct {
		XMLName   xml.Name `xml:"DAV: multistatus"`
		Resources []struct {
			Stats []struct {
				Status string `xml:"DAV: status"`
				Props  struct {
					Used      string `xml:"DAV: quota-used-bytes"`
					Available string `xml:"DAV: quota-available-bytes"`
				} `xml:"DAV: prop"`
			} `xml:"DAV: propstat"`
		} `xml:"DAV: response"`
	}
	if xml.Unmarshal(raw, &response) != nil || len(response.Resources) != 1 {
		return hostUsage{}, errUsageUnavailable
	}
	used, available := int64(-1), int64(-1)
	for _, stat := range response.Resources[0].Stats {
		status := strings.Fields(stat.Status)
		if len(status) < 2 || status[1] != "200" {
			continue
		}
		if value, err := strconv.ParseInt(strings.TrimSpace(stat.Props.Used), 10, 64); err == nil && value >= 0 {
			used = value
		}
		if value, err := strconv.ParseInt(strings.TrimSpace(stat.Props.Available), 10, 64); err == nil && value >= 0 {
			available = value
		}
	}
	if used >= 0 {
		var limit int64
		if available >= 0 && available <= math.MaxInt64-used {
			limit = used + available
		}
		return hostUsage{label: "usageStorage", used: used, limit: limit}, nil
	}
	if available >= 0 {
		return hostUsage{label: "usageAvailable", used: available}, nil
	}
	return hostUsage{}, errUsageUnavailable
}

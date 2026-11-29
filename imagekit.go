package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"time"
)

func imageKitUpload(ctx context.Context, client *http.Client, key string, img preparedImage) (string, error) {
	folder, fileName := path.Split(img.key)
	fields := map[string]string{
		"folder":   path.Join("/", folder),
		"fileName": fileName,
		// Preserve PicFlow's path without replacing an existing asset on a name collision.
		"useUniqueFileName": "false",
		"overwriteFile":     "false",
		"responseFields":    "isPrivateFile,isPublished",
	}
	req, err := multipartUploadRequest(ctx, "https://upload.imagekit.io/api/v1/files/upload", "file", img, fields)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(key, "")
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var result struct {
		URL           string
		IsPrivateFile bool
		IsPublished   *bool
	}
	if json.Unmarshal(data, &result) != nil || result.IsPrivateFile || (result.IsPublished != nil && !*result.IsPublished) {
		return "", errRemoteLink
	}
	return publicAddress(result.URL)
}

func imageKitGet(ctx context.Context, client *http.Client, key, route string, query url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.imagekit.io/v1/"+route, nil)
	if err != nil {
		return nil, err
	}
	req.URL.RawQuery = query.Encode()
	req.SetBasicAuth(key, "")
	return sendProviderRequest(client, req)
}

func imageKitTestConnection(ctx context.Context, client *http.Client, key string) error {
	data, err := imageKitGet(ctx, client, key, "files", url.Values{"limit": {"1"}})
	if err != nil {
		return err
	}
	var files []json.RawMessage
	if json.Unmarshal(data, &files) != nil || files == nil {
		return errHostConfig
	}
	return nil
}

func imageKitUsage(ctx context.Context, client *http.Client, key string) (hostUsage, error) {
	// ImageKit's end date is exclusive. Use the last 30 complete UTC days.
	end := time.Now().UTC()
	query := url.Values{"startDate": {end.AddDate(0, 0, -30).Format(time.DateOnly)}, "endDate": {end.Format(time.DateOnly)}}
	data, err := imageKitGet(ctx, client, key, "accounts/usage", query)
	if err != nil {
		return hostUsage{}, err
	}
	var result struct {
		MediaLibraryStorageBytes *int64
		BandwidthBytes           *int64
	}
	if json.Unmarshal(data, &result) != nil {
		return hostUsage{}, errUsageUnavailable
	}
	bandwidth := result.BandwidthBytes
	if bandwidth != nil && *bandwidth < 0 {
		bandwidth = nil
	}
	if storage := result.MediaLibraryStorageBytes; storage != nil && *storage >= 0 {
		return hostUsage{label: "usageStorage", used: *storage, bandwidth: usageAmount[int64]{Used: bandwidth}}, nil
	}
	if bandwidth != nil {
		return hostUsage{label: "usageBandwidth", used: *bandwidth}, nil
	}
	return hostUsage{}, errUsageUnavailable
}

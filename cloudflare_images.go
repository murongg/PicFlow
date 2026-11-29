package main

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strings"
)

func cloudflareImagesEndpoint(host provider) string {
	return cloudflareAPI + "/accounts/" + host.bucket + "/images/v1"
}

func cloudflareImagesUpload(ctx context.Context, client *http.Client, host provider, token string, img preparedImage) (string, error) {
	if !strings.HasPrefix(img.mime, "image/") {
		return "", errImageFormat
	}
	if len(img.data) > 10<<20 {
		return "", errImageSize
	}
	req, err := multipartUploadRequest(ctx, cloudflareImagesEndpoint(host), "file", img, map[string]string{"requireSignedURLs": "false"})
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var response struct {
		Success bool
		Result  struct {
			RequireSignedURLs bool
			Variants          []string
		}
	}
	if json.Unmarshal(data, &response) != nil || !response.Success || response.Result.RequireSignedURLs {
		return "", errRemoteLink
	}
	// Each variant has its own public URL. The API does not guarantee their order.
	variant := cmp.Or(host.region, "public")
	var fallback string
	for _, raw := range response.Result.Variants {
		if !strings.HasPrefix(raw, "https://") {
			continue
		}
		u, err := httpAddress(raw)
		if err != nil || u.ForceQuery || strings.Trim(u.Path, "/") == "" {
			continue
		}
		if path.Base(u.Path) == variant {
			return u.String(), nil
		}
		if fallback == "" {
			fallback = u.String()
		}
	}
	if host.region == "" && fallback != "" {
		return fallback, nil
	}
	return "", errRemoteLink
}

func cloudflareImagesUsage(ctx context.Context, client *http.Client, host provider, token string) (hostUsage, error) {
	type stats struct {
		Count struct {
			Current *int64
			Allowed int64
		}
	}
	result, err := cloudflareMetric[stats](ctx, client, cloudflareImagesEndpoint(host)+"/stats", token)
	if err != nil {
		return hostUsage{}, err
	}
	if result.Count.Current == nil || *result.Count.Current < 0 || result.Count.Allowed < 0 {
		return hostUsage{}, errUsageUnavailable
	}
	return hostUsage{label: "images", used: *result.Count.Current, limit: result.Count.Allowed}, nil
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

func cheveretoUpload(ctx context.Context, client *http.Client, host provider, key string, img preparedImage) (string, error) {
	base, err := endpointFor(host)
	if err != nil {
		return "", err
	}
	const uploadPath = "/api/1/upload"
	if !strings.HasSuffix(strings.TrimRight(base.Path, "/"), uploadPath) {
		base = base.JoinPath(uploadPath)
	}
	// Both V3 and V4 accept the key in the POST body, keeping it out of the URL.
	req, err := multipartUploadRequest(ctx, base.String(), "source", img, map[string]string{
		"key": strings.TrimSpace(key), "format": "json",
	})
	if err != nil {
		return "", err
	}
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var result struct {
		Status int `json:"status_code"`
		Image  struct{ URL string }
	}
	if json.Unmarshal(data, &result) != nil {
		return "", errRemoteLink
	}
	if result.Status >= 400 && result.Status <= 599 {
		return "", remoteStatus(result.Status)
	}
	if result.Status != http.StatusOK {
		return "", errRemoteLink
	}
	return publicAddress(result.Image.URL)
}

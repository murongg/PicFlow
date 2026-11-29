package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

func imgbbUpload(ctx context.Context, client *http.Client, key string, img preparedImage) (string, error) {
	if !strings.HasPrefix(img.mime, "image/") {
		return "", errImageFormat
	}
	if len(img.data) > 32<<20 {
		return "", errImageSize
	}
	// Keep the key in the POST body so it cannot appear in a URL or network error.
	req, err := multipartUploadRequest(ctx, "https://api.imgbb.com/1/upload", "image", img, map[string]string{"key": key})
	if err != nil {
		return "", err
	}
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var result struct {
		Success bool
		Data    struct{ URL string }
	}
	if json.Unmarshal(data, &result) != nil || !result.Success {
		return "", errRemoteLink
	}
	return publicAddress(result.Data.URL)
}

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
)

const cloudinaryAPI = "https://api.cloudinary.com"

var cloudinaryName = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func cloudinaryRequest(ctx context.Context, client *http.Client, host provider, cred credentials, method, route string, body io.Reader, contentType string) ([]byte, error) {
	base, err := endpointFor(host)
	if err != nil {
		return nil, err
	}
	target := base.JoinPath("v1_1", host.bucket, route)
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(cred.access, cred.secret)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return sendProviderRequest(client, req)
}

func cloudinaryUpload(ctx context.Context, client *http.Client, host provider, cred credentials, img preparedImage) (string, error) {
	resource := "raw"
	switch {
	case strings.HasPrefix(img.mime, "image/"):
		resource = "image"
	case strings.HasPrefix(img.mime, "video/"), strings.HasPrefix(img.mime, "audio/"):
		resource = "video"
	}
	publicID := img.key
	// Cloudinary adds the delivery extension for image and video assets. Raw assets keep it in the ID.
	if resource != "raw" {
		publicID = strings.TrimSuffix(publicID, path.Ext(publicID))
	}
	body, contentType, err := multipartBody("file", img, map[string]string{"public_id": publicID})
	if err != nil {
		return "", err
	}
	data, err := cloudinaryRequest(ctx, client, host, cred, http.MethodPost, resource+"/upload", body, contentType)
	if err != nil {
		return "", err
	}
	var result struct {
		SecureURL string `json:"secure_url"`
	}
	if json.Unmarshal(data, &result) != nil || !strings.HasPrefix(result.SecureURL, "https://") {
		return "", errRemoteLink
	}
	return publicAddress(result.SecureURL)
}

func cloudinaryPing(ctx context.Context, client *http.Client, host provider, cred credentials) error {
	data, err := cloudinaryRequest(ctx, client, host, cred, http.MethodGet, "ping", nil, "")
	if err != nil {
		return err
	}
	var reply struct{ Status string }
	if json.Unmarshal(data, &reply) != nil || reply.Status != "ok" {
		return errHostConfig
	}
	return nil
}

func cloudinaryUsage(ctx context.Context, client *http.Client, host provider, cred credentials) (hostUsage, error) {
	data, err := cloudinaryRequest(ctx, client, host, cred, http.MethodGet, "usage", nil, "")
	if err != nil {
		return hostUsage{}, err
	}
	var result struct {
		Storage, Bandwidth usageAmount[int64]
		Credits            usageAmount[float64]
	}
	if json.Unmarshal(data, &result) != nil || result.Storage.Used == nil || *result.Storage.Used < 0 {
		return hostUsage{}, errUsageUnavailable
	}
	return hostUsage{label: "usageStorage", used: *result.Storage.Used, limit: max(0, result.Storage.Limit), bandwidth: result.Bandwidth, credits: result.Credits}, nil
}

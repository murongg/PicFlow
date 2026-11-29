package main

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

var uploadcareFileID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func uploadcareUpload(ctx context.Context, client *http.Client, host provider, cred credentials, img preparedImage) (string, error) {
	if !strings.HasPrefix(img.mime, "image/") {
		return "", errImageFormat
	}
	req, err := multipartUploadRequest(ctx, "https://upload.uploadcare.com/base/", "file", img, map[string]string{"UPLOADCARE_PUB_KEY": host.bucket, "UPLOADCARE_STORE": "1"})
	if err != nil {
		return "", err
	}
	if cred.secret != "" {
		req.Header.Set("Authorization", "Bearer "+uploadcareUploadToken(cred.secret, time.Now()))
	}
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var files map[string]string
	if json.Unmarshal(data, &files) != nil {
		return "", errRemoteLink
	}
	id := cmp.Or(files["file"], files[path.Base(img.key)])
	if !uploadcareFileID.MatchString(id) {
		return "", errRemoteLink
	}
	cdn, err := httpAddress(host.domain)
	if err != nil {
		return "", err
	}
	return cdn.JoinPath(id).String() + "/", nil
}

func uploadcareUploadToken(secret string, now time.Time) string {
	encoding := base64.RawURLEncoding
	header := encoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := fmt.Sprintf(`{"iat":%d,"exp":%d,"uc":{"restrictions":{"scope":["/base/"]}}}`, now.Unix(), now.Add(5*time.Minute).Unix())
	unsigned := header + "." + encoding.EncodeToString([]byte(payload))
	// Uploadcare signs with the raw SHA-256 digest of the dashboard secret.
	key := sha256.Sum256([]byte(secret))
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte(unsigned))
	return unsigned + "." + encoding.EncodeToString(mac.Sum(nil))
}

func uploadcareUsage(ctx context.Context, client *http.Client, project, token string) (hostUsage, error) {
	if token == "" {
		return hostUsage{}, errUsageUnavailable
	}
	// Today's UTC totals can still change. Look back a week to allow for reporting lag.
	now := time.Now().UTC()
	start, end := now.AddDate(0, 0, -7).Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly)
	query := url.Values{"from": {start}, "to": {end}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.uploadcare.com/projects/"+url.PathEscape(project)+"/usage/?"+query.Encode(), nil)
	if err != nil {
		return hostUsage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return hostUsage{}, err
	}
	var report struct {
		Units struct{ Storage, Traffic, Operations string }
		Data  []struct {
			Date                         string
			Storage, Traffic, Operations *int64
		}
	}
	if json.Unmarshal(data, &report) != nil || report.Units.Storage != "bytes" {
		return hostUsage{}, errUsageUnavailable
	}
	var latest hostUsage
	for _, day := range report.Data {
		if day.Date < start || day.Date > end || day.Date <= latest.day {
			continue
		}
		if _, err := time.Parse(time.DateOnly, day.Date); err != nil {
			continue
		}
		if day.Storage == nil || *day.Storage < 0 {
			continue
		}
		latest = hostUsage{day: day.Date, label: "usageStorage", used: *day.Storage}
		if report.Units.Traffic == "bytes" && day.Traffic != nil && *day.Traffic >= 0 {
			latest.bandwidth.Used = day.Traffic
		}
		if report.Units.Operations == "operations" && day.Operations != nil && *day.Operations >= 0 {
			latest.operations = day.Operations
		}
	}
	if latest.day == "" {
		return hostUsage{}, errUsageUnavailable
	}
	return latest, nil
}

package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errQiniuUsageUnavailable = errors.New("Qiniu usage unavailable")

var qiniuZone = time.FixedZone("UTC+8", 8*60*60)

const (
	qiniuStatsEndpoint = "https://api.qiniuapi.com"
	qiniuBillEndpoint  = "https://api.qiniu.com"
	qiniuQueryTime     = "20060102150405"
	qiniuFreeGB        = 10
)

type qiniuSamples struct {
	Times []int64
	Datas []*int64
}

func qiniuDay(now time.Time) time.Time {
	local := now.In(qiniuZone)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, qiniuZone)
}

func qiniuMonthStart(now time.Time) time.Time {
	day := qiniuDay(now)
	return day.AddDate(0, 0, 1-day.Day())
}

func qiniuUsageAPI(host provider) (region, endpoint string) {
	region = host.region
	if region == "" {
		if address, err := endpointFor(host); err == nil {
			name, _ := strings.CutPrefix(address.Hostname(), "s3.")
			region, _ = strings.CutSuffix(name, ".qiniucs.com")
		}
	}
	// S3 and Kodo use different identifiers for some of the same regions.
	switch region {
	case "cn-east-1":
		region = "z0"
	case "cn-north-1":
		region = "z1"
	case "cn-south-1":
		region = "z2"
	case "us-north-1":
		region = "na0"
	case "ap-southeast-1":
		region = "as0"
	case "ap-southeast-2", "ap-southeast-3":
		return region, "https://api-" + region + ".qiniuapi.com"
	case "z0", "z1", "z2", "na0", "as0", "cn-east-2":
	default:
		return "", ""
	}
	return region, qiniuStatsEndpoint
}

func fetchQiniuUsage(ctx context.Context, client *http.Client, endpoint, region, bucket string, cred credentials, now time.Time) (int64, error) {
	if region == "" || bucket == "" || cred.access == "" || cred.secret == "" {
		return 0, errHostConfig
	}
	// Five-minute samples are available for the provider's current day.
	start := qiniuDay(now)
	// The still-open interval can contain a zero placeholder.
	end := now.In(qiniuZone).Truncate(5 * time.Minute)
	if !end.After(start) {
		return 0, errQiniuUsageUnavailable
	}
	query := url.Values{
		"begin":  {start.Format(qiniuQueryTime)},
		"end":    {end.Format(qiniuQueryTime)},
		"g":      {"5min"},
		"region": {region},
		"bucket": {bucket},
	}
	samples, err := fetchQiniuSamples(ctx, client, endpoint, query, cred, now)
	if err != nil {
		return 0, err
	}
	var latest, size int64
	for i, timestamp := range samples.Times {
		if sample := samples.Datas[i]; timestamp > latest && timestamp < end.Unix() && sample != nil && *sample >= 0 {
			latest, size = timestamp, *sample
		}
	}
	if latest == 0 {
		return 0, errQiniuUsageUnavailable
	}
	return size, nil
}

func fetchQiniuSamples(ctx context.Context, client *http.Client, endpoint string, query url.Values, cred credentials, now time.Time) (qiniuSamples, error) {
	var samples qiniuSamples
	raw, err := qiniuGET(ctx, client, endpoint+"/v6/space?"+query.Encode(), cred, now)
	if err != nil {
		return samples, err
	}
	if err := json.Unmarshal(raw, &samples); err != nil || len(samples.Times) != len(samples.Datas) {
		return samples, errQiniuUsageUnavailable
	}
	return samples, nil
}

func qiniuGET(ctx context.Context, client *http.Client, address string, cred credentials, now time.Time) ([]byte, error) {
	if cred.access == "" || cred.secret == "" {
		return nil, errHostConfig
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	const contentType = "application/x-www-form-urlencoded"
	date := now.UTC().Format("20060102T150405Z")
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Qiniu-Date", date)
	mac := hmac.New(sha1.New, []byte(cred.secret))
	fmt.Fprintf(mac, "GET %s\nHost: %s\nContent-Type: %s\nX-Qiniu-Date: %s\n\n", req.URL.RequestURI(), req.Host, contentType, date)
	req.Header.Set("Authorization", "Qiniu "+cred.access+":"+base64.URLEncoding.EncodeToString(mac.Sum(nil)))

	return sendProviderRequest(client, req)
}

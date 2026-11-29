package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type qiniuMonth struct {
	start          time.Time
	used, freeUsed float64
	estimated      bool
}

func fetchQiniuBill(ctx context.Context, client *http.Client, endpoint string, cred credentials, now time.Time) (qiniuMonth, error) {
	const dateFormat = "2006-01-02T00:00:00"
	month := qiniuMonth{start: qiniuMonthStart(now)}
	day := qiniuDay(now)
	// Today's snapshot is published at 08:00. The first day's snapshot covers the previous month.
	if now.In(qiniuZone).Hour() < 8 {
		day = day.AddDate(0, 0, -1)
	}
	if !day.After(month.start) {
		return month, errQiniuUsageUnavailable
	}
	date := day.Format(dateFormat)
	query := url.Values{"date": {date}}
	raw, err := qiniuGET(ctx, client, endpoint+"/billing-api/v2/bill/snapshot?"+query.Encode(), cred, now)
	if err != nil {
		return month, err
	}
	var response struct {
		Code *int
		Data struct {
			List []struct {
				Product, Item, Start, End string
				Unit                      string `json:"usage_unit"`
				Scale                     int64  `json:"usage_coefficient"`
				Total                     *int64 `json:"total_usage"`
				Free                      *int64 `json:"package_usage"`
			}
		}
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Code == nil || *response.Code != 0 {
		return month, errQiniuUsageUnavailable
	}
	found := false
	for _, row := range response.Data.List {
		if row.End != date || (row.Product != "对象存储" && !strings.EqualFold(row.Product, "Kodo")) {
			continue
		}
		item, _, _ := strings.Cut(row.Item, "-")
		switch strings.TrimSpace(item) {
		case "存储空间", "标准存储", "标准存储空间", "Standard Storage":
		default:
			continue
		}
		start, err := time.ParseInLocation(dateFormat, row.Start, qiniuZone)
		if err != nil || start.Before(month.start) || !start.Before(day) || !strings.EqualFold(row.Unit, "GB") ||
			row.Scale <= 0 || row.Total == nil || row.Free == nil || *row.Total < 0 || *row.Free < 0 || *row.Free > *row.Total {
			return month, errQiniuUsageUnavailable
		}
		month.used += float64(*row.Total) / float64(row.Scale)
		month.freeUsed += float64(*row.Free) / float64(row.Scale)
		found = true
	}
	if !found {
		return month, errQiniuUsageUnavailable
	}
	return month, nil
}

func estimateQiniuMonth(ctx context.Context, client *http.Client, endpoint string, cred credentials, now time.Time) (qiniuMonth, error) {
	month := qiniuMonth{start: qiniuMonthStart(now), estimated: true}
	day := qiniuDay(now)
	if day.Equal(month.start) {
		return month, errQiniuUsageUnavailable
	}
	query := url.Values{
		"begin": {month.start.Format(qiniuQueryTime)},
		"end":   {day.Format(qiniuQueryTime)},
		"g":     {"day"},
	}
	samples, err := fetchQiniuSamples(ctx, client, endpoint, query, cred, now)
	if err != nil {
		return month, err
	}
	var seen [31]bool
	var total float64
	count := 0
	for i, stamp := range samples.Times {
		if stamp < month.start.Unix() || stamp >= day.Unix() {
			continue
		}
		d := time.Unix(stamp, 0).In(qiniuZone).Day() - 1
		sample := samples.Datas[i]
		if seen[d] || sample == nil || *sample < 0 {
			return month, errQiniuUsageUnavailable
		}
		seen[d] = true
		count++
		total += float64(*sample)
	}
	if count != day.Day()-1 {
		return month, errQiniuUsageUnavailable
	}
	// The billing quantity is the completed daily sizes divided by the total calendar days.
	days := month.start.AddDate(0, 1, -1).Day()
	month.used = total / (1 << 30) / float64(days)
	month.freeUsed = min(qiniuFreeGB, month.used)
	return month, nil
}

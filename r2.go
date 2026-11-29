package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	cloudflareAPI = "https://api.cloudflare.com/client/v4"
	r2FreeGBMonth = 10
	bytesPerGB    = 1_000_000_000
)

var errR2UsageUnavailable = errors.New("R2 usage unavailable")

type r2Usage struct {
	amount  float64
	billing bool
}

func r2AccountID(endpoint string) string {
	u, err := httpAddress(endpoint)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	account, domain, ok := strings.Cut(strings.ToLower(u.Hostname()), ".")
	if !ok || !validCloudflareAccountID(account) {
		return ""
	}
	switch domain {
	case "r2.cloudflarestorage.com", "eu.r2.cloudflarestorage.com", "fedramp.r2.cloudflarestorage.com":
		return account
	}
	return ""
}

func validCloudflareAccountID(account string) bool {
	if len(account) != 32 {
		return false
	}
	_, err := hex.DecodeString(account)
	return err == nil
}

type cloudflareUsageRow struct {
	ServiceName        string
	ServiceFamilyName  string
	BillingPeriodStart string
	SubscriptionID     string
	ConsumedUnit       string
	ConsumedQuantity   *float64
}

func r2BillableStorage(rows []cloudflareUsageRow) (float64, bool) {
	var period time.Time
	var subscription string
	var amount float64
	usable := false
	for _, row := range rows {
		name, _, _ := strings.Cut(strings.ToLower(row.ServiceName), "(")
		switch strings.TrimSpace(name) {
		case "r2 data storage", "r2 standard storage", "r2 standard data storage", "r2 storage":
		default:
			continue
		}
		if row.ServiceFamilyName != "" && !strings.EqualFold(row.ServiceFamilyName, "R2") {
			continue
		}
		start, err := time.Parse(time.RFC3339, row.BillingPeriodStart)
		if err != nil {
			return 0, false
		}
		if start.Before(period) {
			continue
		}
		// Cloudflare can return the previous cycle alongside the latest one.
		if start.After(period) {
			period, subscription, amount, usable = start, "", 0, true
		}
		unit := strings.ToLower(strings.TrimSpace(row.ConsumedUnit))
		if (unit != "gb-month" && unit != "gb-months") || row.ConsumedQuantity == nil || *row.ConsumedQuantity < 0 {
			usable = false
			continue
		}
		// Separate subscriptions in the same cycle have separate allowances.
		if id := row.SubscriptionID; id != "" {
			if subscription != "" && subscription != id {
				usable = false
			}
			subscription = id
		}
		amount += *row.ConsumedQuantity
	}
	return amount, usable && !math.IsInf(amount, 0)
}

func cloudflareMetric[T any](ctx context.Context, client *http.Client, url, token string) (T, error) {
	var response struct {
		Success bool
		Result  T
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return response.Result, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return response.Result, err
	}
	if json.Unmarshal(data, &response) != nil || !response.Success {
		return response.Result, errUsageUnavailable
	}
	return response.Result, nil
}

func fetchR2Usage(ctx context.Context, client *http.Client, base, account, token string) (r2Usage, error) {
	accountURL := base + "/accounts/" + account
	// Without from/to, the billing API returns the account's current cycle.
	billingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	rows, err := cloudflareMetric[[]cloudflareUsageRow](billingCtx, client, accountURL+"/billable-usage", token)
	cancel()
	if err == nil {
		if amount, ok := r2BillableStorage(rows); ok {
			return r2Usage{amount: amount, billing: true}, nil
		}
	}

	type storage struct {
		Standard struct {
			Published struct {
				PayloadSize  *uint64
				MetadataSize uint64
			}
		}
	}
	metrics, err := cloudflareMetric[storage](ctx, client, accountURL+"/r2/metrics", token)
	if err != nil {
		return r2Usage{}, err
	}
	objects := metrics.Standard.Published
	if objects.PayloadSize == nil {
		return r2Usage{}, errR2UsageUnavailable
	}
	return r2Usage{amount: (float64(*objects.PayloadSize) + float64(objects.MetadataSize)) / bytesPerGB}, nil
}

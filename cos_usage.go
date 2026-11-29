package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

func cosUsagePage(ctx context.Context, client *http.Client, host provider, cred credentials, query url.Values) (*http.Response, error) {
	base, err := endpointFor(host)
	if err != nil {
		return nil, err
	}
	if host.bucket == "" || cred.access == "" || cred.secret == "" {
		return nil, errHostConfig
	}
	prefix := host.bucket + "."
	if !strings.HasPrefix(base.Hostname(), prefix) {
		base.Host = prefix + base.Host
	}
	target := base.JoinPath("/")
	// COS signs percent-encoded parameter values, with spaces encoded as %20.
	target.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	now := time.Now().Unix()
	valid := fmt.Sprintf("%d;%d", now-60, now+300)
	canonical := "get\n" + req.URL.Path + "\n" + target.RawQuery + "\nhost=" + url.QueryEscape(req.Host) + "\n"
	hash := sha1.Sum([]byte(canonical))
	mac := hmac.New(sha1.New, []byte(cred.secret))
	_, _ = mac.Write([]byte(valid))
	key := hex.EncodeToString(mac.Sum(nil))
	mac = hmac.New(sha1.New, []byte(key))
	_, _ = fmt.Fprintf(mac, "sha1\n%s\n%x\n", valid, hash)
	req.Header.Set("Authorization", "q-sign-algorithm=sha1&q-ak="+url.QueryEscape(cred.access)+
		"&q-sign-time="+valid+"&q-key-time="+valid+"&q-header-list=host&q-url-param-list="+strings.Join(keys, ";")+
		"&q-signature="+hex.EncodeToString(mac.Sum(nil)))
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, remoteStatus(response.StatusCode)
	}
	return response, nil
}

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/net/http/httpguts"
)

type customUpload struct {
	Method, FileField, ResultPath string
}

func requestOptions(cred credentials) (map[string]string, map[string]string, error) {
	var headers, fields map[string]string
	if cred.headers != "" && json.Unmarshal([]byte(cred.headers), &headers) != nil {
		return nil, nil, errHostConfig
	}
	if cred.fields != "" && json.Unmarshal([]byte(cred.fields), &fields) != nil {
		return nil, nil, errHostConfig
	}
	for key, value := range headers {
		if !httpguts.ValidHeaderFieldName(key) || !httpguts.ValidHeaderFieldValue(value) {
			return nil, nil, errHostConfig
		}
		switch http.CanonicalHeaderKey(key) {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection":
			return nil, nil, errHostConfig
		}
	}
	return headers, fields, nil
}

func multipartBody(fileField string, file preparedImage, fields map[string]string) (*bytes.Buffer, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return nil, "", err
		}
	}
	header := make(textproto.MIMEHeader)
	if strings.ContainsAny(fileField, "\r\n\x00") {
		return nil, "", errHostConfig
	}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": fileField, "filename": path.Base(file.key)}))
	header.Set("Content-Type", file.mime)
	part, err := writer.CreatePart(header)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(file.data); err != nil {
		return nil, "", err
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return &body, writer.FormDataContentType(), nil
}

func multipartUploadRequest(ctx context.Context, endpoint, field string, img preparedImage, fields map[string]string) (*http.Request, error) {
	body, contentType, err := multipartBody(field, img, fields)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	return req, nil
}

func configuredHTTP(ctx context.Context, client *http.Client, host provider, cred credentials, file preparedImage) (string, error) {
	u, err := endpointFor(host)
	if err != nil {
		return "", err
	}
	method, contentType := http.MethodPost, file.mime
	body := bytes.NewBuffer(file.data)
	options := host.custom
	headers, fields, err := requestOptions(cred)
	if err != nil {
		return "", err
	}
	if host.backend == "lsky" {
		u = u.JoinPath("api/v1/upload")
		options = &customUpload{Method: http.MethodPost, FileField: "file", ResultPath: "data.links.url"}
	}
	if options.Method != "" {
		method = options.Method
	}
	if options.FileField != "" {
		body, contentType, err = multipartBody(options.FileField, file, fields)
		if err != nil {
			return "", err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return "", err
	}
	setStorageAuth(req, cred)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if options.FileField != "" || req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	if options.ResultPath == "" {
		return providerObjectURL(host, file.key)
	}
	var result any
	if json.Unmarshal(data, &result) != nil {
		return "", errRemoteLink
	}
	if host.backend == "lsky" {
		object, _ := result.(map[string]any)
		if object["status"] != true {
			return "", errRemoteLink
		}
	}
	for _, field := range strings.Split(options.ResultPath, ".") {
		object, _ := result.(map[string]any)
		result = object[field]
	}
	href, _ := result.(string)
	return publicAddress(href)
}

func alistUpload(ctx context.Context, client *http.Client, host provider, cred credentials, file preparedImage) (string, error) {
	base, err := endpointFor(host)
	if err != nil {
		return "", err
	}
	target := "/" + strings.TrimLeft(path.Join(host.bucket, file.key), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, base.JoinPath("api/fs/put").String(), bytes.NewReader(file.data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", cred.secret)
	req.Header.Set("File-Path", escapeObjectKey(target))
	req.Header.Set("Content-Type", file.mime)
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var result struct{ Code int }
	if json.Unmarshal(data, &result) != nil || result.Code != 200 {
		if result.Code >= 400 && result.Code <= 599 {
			return "", remoteStatus(result.Code)
		}
		return "", errRemoteLink
	}
	if host.domain != "" {
		return providerObjectURL(host, strings.TrimPrefix(target, "/"))
	}
	return base.JoinPath("d", target).String(), nil
}

func localUpload(host provider, file preparedImage) (string, error) {
	root, err := os.OpenRoot(host.endpoint)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dest := filepath.FromSlash(file.key)
	if err := root.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return "", err
	}
	temp := filepath.Join(filepath.Dir(dest), ".picflow-"+rand.Text()+".tmp")
	output, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	_, writeErr := output.Write(file.data)
	if err := errors.Join(writeErr, output.Close()); err != nil {
		return "", err
	}
	if err := root.Rename(temp, dest); err != nil {
		return "", err
	}
	if host.domain != "" {
		return providerObjectURL(host, file.key)
	}
	path := filepath.ToSlash(filepath.Join(host.endpoint, dest))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String(), nil
}

func recordAddress(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err == nil && u.Scheme == "file" && u.User == nil && u.Host == "" && strings.HasPrefix(u.Path, "/") {
		return u.String(), nil
	}
	return publicAddress(raw)
}

func checkHostedEndpoint(ctx context.Context, client *http.Client, host provider, cred credentials) error {
	base, err := endpointFor(host)
	if err != nil {
		return err
	}
	endpoint := ""
	if host.backend == "alist" {
		endpoint = "api/me"
	} else if host.backend == "lsky" {
		endpoint = "api/v1/profile"
	}
	method := http.MethodGet
	if endpoint == "" {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(ctx, method, base.JoinPath(endpoint).String(), nil)
	if err != nil {
		return err
	}
	setStorageAuth(req, cred)
	if host.backend == "alist" {
		req.Header.Set("Authorization", cred.secret)
	}
	req.Header.Set("Accept", "application/json")
	if host.custom != nil {
		headers, _, err := requestOptions(cred)
		if err != nil {
			return err
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
	}
	_, err = sendProviderRequest(client, req)
	return err
}

func validateLocalHost(host provider) error {
	if !filepath.IsAbs(host.endpoint) {
		return errHostConfig
	}
	info, err := os.Stat(host.endpoint)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: local directory is unavailable", errHostConfig)
	}
	if host.domain != "" {
		_, err := httpAddress(host.domain)
		return err
	}
	return nil
}

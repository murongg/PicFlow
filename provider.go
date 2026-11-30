package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

type credentials struct{ access, secret, headers, fields, r2Token string }

var providerClient = &http.Client{
	Timeout:       60 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var errHostConfig = errors.New("invalid image host configuration")
var errRemoteLink = errors.New("the server returned no valid public image URL")

type remoteStatus int

func (r remoteStatus) Error() string { return fmt.Sprintf("HTTP %d", r) }

func isS3(backend string) bool {
	switch backend {
	case "r2", "s3", "minio", "oss", "cos", "qn":
		return true
	}
	return false
}

func httpAddress(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errHostConfig
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, errHostConfig
	}
	return u, nil
}

func publicAddress(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return "", errRemoteLink
	}
	return u.String(), nil
}

func endpointFor(p provider) (*url.URL, error) {
	raw := p.endpoint
	if raw == "" {
		switch p.backend {
		case "s3":
			region := p.region
			if region == "" {
				region = "us-east-1"
			}
			raw = "https://s3." + region + ".amazonaws.com"
		case "gh":
			raw = "https://api.github.com"
		case "up":
			raw = "https://v0.api.upyun.com"
		case "see":
			raw = "https://s.ee"
		case "cloudinary":
			raw = cloudinaryAPI
		case "imgur":
			raw = "https://api.imgur.com"
		}
	}
	return httpAddress(raw)
}

func providerObjectURL(p provider, key string) (string, error) {
	if p.domain != "" {
		base, err := httpAddress(p.domain)
		if err != nil {
			return "", err
		}
		appendObjectKey(base, key)
		return base.String(), nil
	}
	if p.backend == "obs" {
		target, err := obsURL(p, key)
		if err != nil {
			return "", err
		}
		return target.String(), nil
	}
	if p.backend == "http" || p.backend == "dav" {
		base, err := endpointFor(p)
		if err != nil {
			return "", err
		}
		appendObjectKey(base, key)
		return base.String(), nil
	}
	return "", errHostConfig
}

func validateHost(p provider, cred credentials) error {
	switch p.backend {
	case "cloudflareimages":
		if !validCloudflareAccountID(p.bucket) || strings.TrimSpace(cred.secret) == "" || strings.ContainsAny(p.region, "/\\?#%") || p.region == "." || p.region == ".." {
			return errHostConfig
		}
		return nil
	case "uploadcare":
		u, err := httpAddress(p.domain)
		if err != nil || u.Scheme != "https" || u.ForceQuery || !safeRecordKey(p.bucket) {
			return errHostConfig
		}
		return nil
	case "imgbb", "imagekit":
		if strings.TrimSpace(cred.secret) == "" {
			return errHostConfig
		}
		return nil
	case "local":
		return validateLocalHost(p)
	case "sftp":
		return validateSFTP(p, cred)
	}
	base, err := endpointFor(p)
	if err != nil {
		return err
	}
	if p.domain != "" {
		if _, err := httpAddress(p.domain); err != nil {
			return err
		}
	}
	if isS3(p.backend) || p.backend == "up" {
		if p.bucket == "" || strings.ContainsAny(p.bucket, "/\\?#%") || cred.access == "" || cred.secret == "" {
			return errHostConfig
		}
		_, err := providerObjectURL(p, "example.png")
		return err
	}
	switch p.backend {
	case "obs", "cloudinary":
		if base.Scheme != "https" || (base.Path != "" && base.Path != "/") || base.ForceQuery || cred.access == "" || cred.secret == "" {
			return errHostConfig
		}
		if p.backend == "obs" && !obsBucketName.MatchString(p.bucket) || p.backend == "cloudinary" && !cloudinaryName.MatchString(p.bucket) {
			return errHostConfig
		}
	case "gh":
		owner, repo, ok := strings.Cut(p.bucket, "/")
		if !ok || owner == "" || repo == "" || strings.ContainsAny(owner+repo, "/\\?#%") || cred.secret == "" {
			return errHostConfig
		}
	case "see":
		if cred.secret == "" {
			return errHostConfig
		}
	case "chevereto":
		if strings.TrimSpace(cred.secret) == "" || base.ForceQuery {
			return errHostConfig
		}
	case "imgur":
		if cred.access == "" && cred.secret == "" {
			return errHostConfig
		}
	case "alist", "lsky":
		if cred.secret == "" {
			return errHostConfig
		}
	case "dav", "http":
		if p.custom != nil {
			if p.custom.Method != http.MethodPost && p.custom.Method != http.MethodPut {
				return errHostConfig
			}
			if _, fields, err := requestOptions(cred); err != nil || (len(fields) != 0 && p.custom.FileField == "") {
				return errHostConfig
			}
		}
	default:
		return errHostConfig
	}
	return nil
}

func uploadImage(ctx context.Context, client *http.Client, p provider, cred credentials, img preparedImage) (string, error) {
	if err := validateHost(p, cred); err != nil {
		return "", err
	}
	switch p.backend {
	case "obs":
		if _, err := obsRequest(ctx, client, p, cred, http.MethodPut, "", img); err != nil {
			return "", err
		}
	case "cloudflareimages":
		return cloudflareImagesUpload(ctx, client, p, cred.secret, img)
	case "uploadcare":
		return uploadcareUpload(ctx, client, p, cred, img)
	case "imgbb":
		return imgbbUpload(ctx, client, cred.secret, img)
	case "chevereto":
		return cheveretoUpload(ctx, client, p, cred.secret, img)
	case "imagekit":
		return imageKitUpload(ctx, client, cred.secret, img)
	case "cloudinary":
		return cloudinaryUpload(ctx, client, p, cred, img)
	case "local":
		return localUpload(p, img)
	case "alist":
		return alistUpload(ctx, client, p, cred, img)
	case "lsky":
		return configuredHTTP(ctx, client, p, cred, img)
	case "http":
		if p.custom != nil {
			return configuredHTTP(ctx, client, p, cred, img)
		}
		if _, err := storageRequest(ctx, client, p, cred, http.MethodPut, img); err != nil {
			return "", err
		}
	case "gh":
		return githubUpload(ctx, client, p, cred, img)
	case "see", "imgur":
		return multipartUpload(ctx, client, p, cred, img)
	case "sftp":
		if err := sftpUpload(ctx, p, cred, img); err != nil {
			return "", err
		}
	default:
		if _, err := storageRequest(ctx, client, p, cred, http.MethodPut, img); err != nil {
			return "", err
		}
	}
	return providerObjectURL(p, img.key)
}

func supportsConnectionTest(backend string) bool {
	switch backend {
	case "imgbb", "uploadcare", "chevereto":
		// Testing these upload APIs would create a file on the user's host.
		return false
	}
	return true
}

func testConnection(ctx context.Context, client *http.Client, p provider, cred credentials) error {
	if err := validateHost(p, cred); err != nil {
		return err
	}
	if !supportsConnectionTest(p.backend) {
		return errors.ErrUnsupported
	}
	switch p.backend {
	case "obs":
		_, err := obsRequest(ctx, client, p, cred, http.MethodHead, "", preparedImage{})
		return err
	case "cloudflareimages":
		_, err := cloudflareImagesUsage(ctx, client, p, cred.secret)
		return err
	case "imagekit":
		return imageKitTestConnection(ctx, client, cred.secret)
	case "cloudinary":
		return cloudinaryPing(ctx, client, p, cred)
	case "local":
		return nil
	case "http", "alist", "lsky":
		return checkHostedEndpoint(ctx, client, p, cred)
	case "sftp":
		return testSFTP(ctx, p, cred)
	case "gh", "see", "imgur":
		base, _ := endpointFor(p)
		endpoint := ""
		switch p.backend {
		case "gh":
			endpoint = "repos/" + p.bucket
		case "see":
			endpoint = "api/v1/files"
		case "imgur":
			endpoint = "3/credits"
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath(endpoint).String(), nil)
		if err != nil {
			return errHostConfig
		}
		setAPIAuth(req, p, cred)
		data, err := sendProviderRequest(client, req)
		if err != nil {
			return err
		}
		if p.backend == "gh" && p.domain == "" {
			var repo struct{ Private bool }
			if json.Unmarshal(data, &repo) == nil && repo.Private {
				return errRemoteLink
			}
		}
		return nil
	case "dav":
		_, err := storageRequest(ctx, client, p, cred, "PROPFIND", preparedImage{})
		return err
	default:
		_, err := storageRequest(ctx, client, p, cred, http.MethodHead, preparedImage{})
		return err
	}
}

func storageRequest(ctx context.Context, client *http.Client, p provider, cred credentials, method string, img preparedImage) ([]byte, error) {
	base, _ := endpointFor(p)
	if isS3(p.backend) || p.backend == "up" {
		if p.backend == "cos" || p.backend == "oss" {
			prefix := p.bucket + "."
			if !strings.HasPrefix(base.Host, prefix) {
				base.Host = prefix + base.Host
			}
		} else {
			base = base.JoinPath(p.bucket)
		}
	}
	if p.backend == "dav" && method == http.MethodPut {
		parent := path.Dir(img.key)
		if parent != "." {
			dir := base
			for segment := range strings.SplitSeq(parent, "/") {
				dir = dir.JoinPath(segment)
				req, _ := http.NewRequestWithContext(ctx, "MKCOL", dir.String(), nil)
				setStorageAuth(req, cred)
				_, err := sendProviderRequest(client, req)
				// An existing collection returns 405.
				if err != nil && !errors.Is(err, remoteStatus(http.StatusMethodNotAllowed)) {
					return nil, err
				}
			}
		}
	}
	dest := base.JoinPath(img.key)
	req, err := http.NewRequestWithContext(ctx, method, dest.String(), bytes.NewReader(img.data))
	if err != nil {
		return nil, errHostConfig
	}
	if img.mime != "" {
		req.Header.Set("Content-Type", img.mime)
	}
	if p.backend == "up" {
		req.Header.Set("Mkdir", "true")
		signUpyunRequest(req, cred)
	} else if isS3(p.backend) {
		if err := signS3Request(ctx, req, p, cred, img.data); err != nil {
			return nil, err
		}
	} else {
		if method == "PROPFIND" {
			req.Header.Set("Depth", "0")
		}
		setStorageAuth(req, cred)
	}
	return sendProviderRequest(client, req)
}

func signUpyunRequest(req *http.Request, cred credentials) {
	day := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", day)
	secret := md5.Sum([]byte(cred.secret))
	signature := hmac.New(sha1.New, []byte(hex.EncodeToString(secret[:])))
	_, _ = io.WriteString(signature, req.Method+"&"+req.URL.RequestURI()+"&"+day)
	req.Header.Set("Authorization", "UPYUN "+cred.access+":"+base64.StdEncoding.EncodeToString(signature.Sum(nil)))
}

func signS3Request(ctx context.Context, req *http.Request, p provider, cred credentials, data []byte) error {
	region := p.region
	if region == "" {
		region = "us-east-1"
		if p.backend == "r2" {
			region = "auto"
		}
	}
	payload := sha256.Sum256(data)
	hash := hex.EncodeToString(payload[:])
	req.Header.Set("X-Amz-Content-Sha256", hash)
	signer := v4.NewSigner(func(o *v4.SignerOptions) { o.DisableURIPathEscaping = true })
	return signer.SignHTTP(ctx, aws.Credentials{AccessKeyID: cred.access, SecretAccessKey: cred.secret}, req, hash, "s3", region, time.Now())
}

func setStorageAuth(req *http.Request, cred credentials) {
	if cred.access != "" {
		req.SetBasicAuth(cred.access, cred.secret)
	} else if cred.secret != "" {
		req.Header.Set("Authorization", "Bearer "+cred.secret)
	}
}

func setAPIAuth(req *http.Request, p provider, cred credentials) {
	if p.backend == "imgur" && cred.secret == "" {
		req.Header.Set("Authorization", "Client-ID "+cred.access)
	} else {
		req.Header.Set("Authorization", "Bearer "+cred.secret)
	}
	if p.backend == "gh" {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "PicFlow")
	}
}

func githubUpload(ctx context.Context, client *http.Client, p provider, cred credentials, img preparedImage) (string, error) {
	base, _ := endpointFor(p)
	location := base.JoinPath("repos", p.bucket, "contents", img.key)
	body := struct {
		Message string `json:"message"`
		Content []byte `json:"content"`
		Branch  string `json:"branch,omitempty"`
		SHA     string `json:"sha,omitempty"`
	}{Message: "Upload image with PicFlow", Content: img.data, Branch: p.region}
	put := func() ([]byte, error) {
		payload, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPut, location.String(), bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		setAPIAuth(req, p, cred)
		return sendProviderRequest(client, req)
	}
	data, err := put()
	if errors.Is(err, remoteStatus(409)) || errors.Is(err, remoteStatus(422)) {
		query := *location
		if p.region != "" {
			query.RawQuery = url.Values{"ref": {p.region}}.Encode()
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, query.String(), nil)
		setAPIAuth(req, p, cred)
		if old, getErr := sendProviderRequest(client, req); getErr == nil {
			var result struct{ SHA string }
			if json.Unmarshal(old, &result) == nil && result.SHA != "" {
				body.SHA = result.SHA
				data, err = put()
			}
		}
	}
	if err != nil {
		return "", err
	}
	if p.domain != "" {
		return providerObjectURL(p, img.key)
	}
	var result struct {
		Content struct {
			URL string `json:"download_url"`
		}
	}
	if json.Unmarshal(data, &result) != nil {
		return "", errRemoteLink
	}
	link, err := publicAddress(result.Content.URL)
	if err != nil {
		return "", err
	}
	// A private repository can return a temporary authenticated URL.
	// Do not persist it or copy its credentials into other apps.
	if strings.Contains(link, "?") {
		return "", errRemoteLink
	}
	return link, nil
}

func multipartUpload(ctx context.Context, client *http.Client, p provider, cred credentials, img preparedImage) (string, error) {
	endpoint, field := "api/v1/file/upload", "file"
	if p.backend == "imgur" {
		endpoint, field = "3/image", "image"
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": path.Base(img.key)}))
	header.Set("Content-Type", img.mime)
	part, err := form.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(img.data); err != nil {
		return "", err
	}
	if p.backend == "see" && p.domain != "" {
		base, _ := httpAddress(p.domain)
		_ = form.WriteField("domain", base.Host)
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	base, _ := endpointFor(p)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base.JoinPath(endpoint).String(), &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	setAPIAuth(req, p, cred)
	data, err := sendProviderRequest(client, req)
	if err != nil {
		return "", err
	}
	var result struct{ Data struct{ URL, Link string } }
	if json.Unmarshal(data, &result) != nil {
		return "", errRemoteLink
	}
	link := result.Data.URL
	if p.backend == "imgur" {
		link = result.Data.Link
	}
	return publicAddress(link)
}

func sendProviderRequest(client *http.Client, req *http.Request) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, remoteStatus(resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

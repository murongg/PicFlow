package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

func readLegacyLibrary(raw []byte) (profileBundle, error) {
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return profileBundle{}, err
		}
		raw, err = readBackupBytes(reader)
		reader.Close()
		if err != nil {
			return profileBundle{}, err
		}
	}
	type record struct {
		URL, ImgURL, Src, Name, FileName, Host, Type, ConfigName string
		CreatedAt                                                json.RawMessage
		Width, Height                                            int
	}
	var data struct {
		Uploaded []record
		Gallery  []record
		PicBed   map[string]json.RawMessage
		Uploader map[string]struct {
			ConfigList []map[string]any
			DefaultID  string
		}
	}
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("[")) {
		if err := json.Unmarshal(raw, &data.Gallery); err != nil {
			return profileBundle{}, err
		}
	} else if err := json.Unmarshal(raw, &data); err != nil {
		return profileBundle{}, err
	}
	out := profileBundle{Library: library{Version: 1}, Secrets: make(map[string]credentialRecord)}
	configs := make(map[string]string)
	addHost := func(id string, settings map[string]any) {
		p, cred, err := migrateHost(id, settings)
		if err != nil {
			out.Skipped++
			return
		}
		if _, exists := out.Secrets[p.id]; exists {
			return
		}
		out.Library.Hosts = append(out.Library.Hosts, saveProvider(p))
		out.Secrets[p.id] = credentialWire(cred)
		configs[id+"/"+legacyString(settings, "_configName", "configName")] = p.id
		if configs[id] == "" {
			configs[id] = p.id
		}
		if configID := legacyString(settings, "_id"); configID != "" {
			configs[configID] = p.id
		}
	}
	for _, id := range slices.Sorted(maps.Keys(data.Uploader)) {
		for _, settings := range data.Uploader[id].ConfigList {
			addHost(id, settings)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(data.PicBed)) {
		if len(data.Uploader[id].ConfigList) != 0 {
			continue
		}
		var fields map[string]any
		if json.Unmarshal(data.PicBed[id], &fields) == nil && len(fields) > 0 {
			addHost(id, fields)
		}
	}
	var selected string
	if json.Unmarshal(data.PicBed["uploader"], &selected) != nil {
		_ = json.Unmarshal(data.PicBed["current"], &selected)
	}
	out.Library.Settings.Host = configs[selected]
	if profile := data.Uploader[selected].DefaultID; profile != "" && configs[profile] != "" {
		out.Library.Settings.Host = configs[profile]
	}
	seen := make(map[string]bool)
	for _, row := range append(data.Uploaded, data.Gallery...) {
		raw := firstText(row.ImgURL, row.URL, row.Src)
		href, err := recordAddress(raw)
		if err != nil {
			out.Skipped++
			continue
		}
		if seen[href] {
			continue
		}
		seen[href] = true
		parsed, _ := url.Parse(href)
		name := firstText(row.FileName, row.Name, path.Base(parsed.Path))
		host := firstText(configs[row.Type+"/"+row.ConfigName], configs[row.Type], row.Host, importedBackend(row.Type))
		var stamp time.Time
		if n, err := strconv.ParseInt(string(row.CreatedAt), 10, 64); err == nil && n > 0 {
			stamp = time.UnixMilli(n)
		} else {
			_ = json.Unmarshal(row.CreatedAt, &stamp)
		}
		out.Library.Images = append(out.Library.Images, savedImage{ID: migrationID(href), Name: name, URL: href, Host: host,
			Created: stamp, Width: row.Width, Height: row.Height})
	}
	if len(out.Library.Hosts) == 0 && len(out.Library.Images) == 0 {
		return profileBundle{}, errors.New("no compatible configurations or history records")
	}
	return out, nil
}

func migrationID(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "import-" + hex.EncodeToString(sum[:12])
}

func firstText(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func legacyString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := values[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func migrateHost(id string, values map[string]any) (provider, credentials, error) {
	backend := importedBackend(id)
	kind := providerKind(backend)
	p := providerTypes[kind]
	if p.id != backend && backend != "sftp" {
		return provider{}, credentials{}, errHostConfig
	}
	value := func(keys ...string) string { return legacyString(values, keys...) }
	name := value("_configName", "configName")
	if name != "" {
		p.name, p.nameKey = name, ""
	}
	p.id, p.backend, p.status = migrationID(id+"\x00"+name), backend, "configured"
	p.domain = value("customUrl", "customDomain", "domain", "customURL")
	p.endpoint = value("endpoint", "url", "host", "server")
	p.region = value("region", "area")
	p.bucket = value("bucket", "bucketName", "options", "repo", "repository", "path")
	cred := credentials{
		access: value("accessKeyId", "accessKeyID", "accessKey", "secretId", "operator", "username", "user", "clientId"),
		secret: value("secretAccessKey", "accessKeySecret", "secretKey", "password", "token", "apiKey"),
	}
	switch backend {
	case "gh":
		p.endpoint, p.region = "", value("branch")
	case "oss":
		if cred.access == "" {
			cred.access = value("accessKeyId")
		}
		if p.endpoint == "" && p.region != "" {
			p.endpoint = "https://s3." + strings.TrimPrefix(p.region, "s3.") + ".aliyuncs.com"
		}
	case "cos":
		if p.endpoint == "" && p.region != "" {
			p.endpoint = "https://cos." + p.region + ".myqcloud.com"
		}
	case "qn":
		if p.endpoint == "" && p.region == "z0" {
			p.endpoint, p.region = "https://s3.cn-east-1.qiniucs.com", "cn-east-1"
		}
	case "local":
		p.endpoint = value("path", "localPath")
	case "sftp":
		p.region = value("fingerprint", "hostFingerprint")
	case "http":
		method := strings.ToUpper(value("method", "requestMethod"))
		if method == "" {
			method = "POST"
		}
		p.custom = &customUpload{Method: method, FileField: value("fileField", "fileKey", "fileName"), ResultPath: value("resultPath", "urlPath", "jsonPath")}
		cred.headers, cred.fields = value("headers"), value("fields", "body")
	}
	if backend == "s3" && p.domain == "" {
		// Older public S3 configurations may omit their default link domain.
		if endpoint, err := endpointFor(p); err == nil && p.bucket != "" {
			p.domain = endpoint.JoinPath(p.bucket).String()
		}
	}
	if prefix := strings.Trim(value("path", "uploadPath"), "/"); backend != "local" && backend != "sftp" && backend != "alist" && prefix != "" && !strings.ContainsAny(prefix, "{}") {
		rules := newState()
		parsed := rules.rulesForUpload()
		parsed.pattern = prefix + "/{yyyy}/{mm}/{hash6}"
		p.rules = &parsed
	}
	return p, cred, validateHost(p, cred)
}

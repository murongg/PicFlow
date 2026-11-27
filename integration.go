package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const uploadAPIAddress = "127.0.0.1:36677"
const uploadAPIMarker = "X-PicFlow-API"

type apiResult struct {
	Success bool     `json:"success"`
	Result  []string `json:"result"`
	Message string   `json:"message,omitempty"`
}

func uploadAPI(submit func(context.Context, []uploadSource, string, string) ([]string, error)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /heartbeat", func(w http.ResponseWriter, r *http.Request) {
		writeAPI(w, http.StatusOK, []string{"alive"}, nil)
	})
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		sources, err := readAPISources(w, r)
		if err != nil {
			writeAPI(w, http.StatusBadRequest, nil, err)
			return
		}
		q := r.URL.Query()
		links, err := submit(r.Context(), sources, q.Get("picbed"), q.Get("configName"))
		writeAPI(w, http.StatusOK, links, err)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		// These endpoints accept local paths and clipboard contents. Native callers
		// need neither a browser Origin nor a CORS exception.
		if (host != "localhost" && host != "127.0.0.1") || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			writeAPI(w, http.StatusForbidden, nil, errors.New("only local native clients are accepted"))
			return
		}
		w.Header().Set(uploadAPIMarker, "1")
		mux.ServeHTTP(w, r)
	})
}

func writeAPI(w http.ResponseWriter, code int, links []string, err error) {
	if links == nil {
		links = []string{}
	}
	out := apiResult{Success: err == nil, Result: links}
	if err != nil {
		out.Message = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(out)
}

func readAPISources(w http.ResponseWriter, r *http.Request) ([]uploadSource, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		r.Body = http.MaxBytesReader(w, r.Body, 4*maxImageBytes)
		reader, err := r.MultipartReader()
		if err != nil {
			return nil, err
		}
		var sources []uploadSource
		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if part.FormName() != "file" && part.FormName() != "files" {
				part.Close()
				continue
			}
			if len(sources) >= 100 || part.FileName() == "" {
				part.Close()
				return nil, errors.New("invalid multipart files")
			}
			data, err := readUploadBytes(part)
			part.Close()
			if err != nil {
				return nil, err
			}
			sources = append(sources, uploadSource{name: part.FileName(), data: data})
		}
		if len(sources) == 0 {
			return nil, errors.New("multipart upload has no files")
		}
		return sources, nil
	}
	if mediaType != "application/json" && r.ContentLength != 0 {
		return nil, errors.New("expected JSON or multipart form data")
	}
	var body struct {
		List []string `json:"list"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(body.List) > 100 {
		return nil, errors.New("at most 100 items per upload")
	}
	var sources []uploadSource
	for _, input := range body.List {
		if strings.Contains(input, "://") {
			source, err := remoteSource(input)
			if err != nil {
				return nil, err
			}
			sources = append(sources, source)
			continue
		}
		if !filepath.IsAbs(input) {
			return nil, errors.New("file paths must be absolute")
		}
		sources = append(sources, uploadSource{name: filepath.Base(input), path: input})
	}
	return sources, nil
}

func (a *app) updateUploadAPI() {
	if a.uploadServer != nil {
		_ = a.uploadServer.Close()
		a.uploadServer = nil
	}
	if !a.apiEnabled || a.quitting {
		return
	}
	listener, err := net.Listen("tcp4", uploadAPIAddress)
	if err != nil {
		a.apiEnabled = false
		a.setStatus("apiUnavailable", "")
		a.persist()
		return
	}
	server := &http.Server{
		Handler: uploadAPI(a.submitAPI), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second,
	}
	a.uploadServer = server
	go func() { _ = server.Serve(listener) }()
}

func (a *app) apiTarget(id, name string) provider {
	if id == "" && name == "" {
		return a.provider(a.host)
	}
	for _, host := range a.providers {
		if (id == "" || host.id == id || host.backend == importedBackend(id)) &&
			(name == "" || a.providerName(host) == name) && host.status != "disabled" {
			return host
		}
	}
	return provider{}
}

func (a *app) submitAPI(ctx context.Context, sources []uploadSource, host, config string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	type submission struct {
		replies []chan uploadResult
		err     error
	}
	ready := make(chan submission, 1)
	mygo.RunOnMain(func() {
		var result submission
		defer func() { ready <- result }()
		if ctx.Err() != nil {
			result.err = ctx.Err()
			return
		}
		target := a.apiTarget(host, config)
		if target.backend == "" {
			result.err = errors.New("upload destination is not configured")
			return
		}
		if a.queuePaused {
			result.err = errors.New("upload queue is paused")
			return
		}
		if len(sources) == 0 {
			sources = a.clipboardImages()
		}
		if len(sources) == 0 {
			result.err = errors.New("clipboard has no images")
			return
		}
		for _, source := range sources {
			reply := make(chan uploadResult, 1)
			if err := a.queueUpload(source, target, a.format, reply); err != nil {
				result.err = errors.New(a.uploadProblem(err))
				return
			}
			result.replies = append(result.replies, reply)
		}
	})
	var submitted submission
	select {
	case submitted = <-ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var links []string
	firstError := submitted.err
	for _, reply := range submitted.replies {
		select {
		case result := <-reply:
			if result.err == nil {
				links = append(links, result.url)
			} else if firstError == nil {
				firstError = errors.New("an upload failed; see the PicFlow queue")
			}
		case <-ctx.Done():
			return links, ctx.Err()
		}
	}
	return links, firstError
}

func runUploadCLI(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("PicFlow upload", flag.ContinueOnError)
	host := flags.String("picbed", "", "provider ID or type")
	config := flags.String("config", "", "saved provider name")
	if err := flags.Parse(args); err != nil {
		return err
	}
	inputs := make([]string, 0, flags.NArg())
	for _, value := range flags.Args() {
		if !strings.Contains(value, "://") {
			var err error
			value, err = filepath.Abs(value)
			if err != nil {
				return err
			}
		}
		inputs = append(inputs, value)
	}
	body, err := json.Marshal(map[string][]string{"list": inputs})
	if err != nil {
		return err
	}
	query := url.Values{"picbed": {*host}, "configName": {*config}}
	client := &http.Client{Timeout: 5*time.Minute + time.Second}
	check, err := client.Get("http://" + uploadAPIAddress + "/heartbeat")
	if err != nil {
		return errors.New("open PicFlow and enable Local Upload API in Settings")
	}
	isPicFlow := check.StatusCode == http.StatusOK && check.Header.Get(uploadAPIMarker) == "1"
	_, _ = io.Copy(io.Discard, io.LimitReader(check.Body, 4096))
	check.Body.Close()
	if !isPicFlow {
		return errors.New("the local port is serving another application")
	}
	res, err := client.Post("http://"+uploadAPIAddress+"/upload?"+query.Encode(), "application/json", bytes.NewReader(body))
	if err != nil {
		return errors.New("open PicFlow and enable Local Upload API in Settings")
	}
	defer res.Body.Close()
	if res.Header.Get(uploadAPIMarker) != "1" {
		return errors.New("the local API is no longer running")
	}
	var result apiResult
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result); err != nil {
		return err
	}
	for _, href := range result.Result {
		if _, err := recordAddress(href); err != nil {
			return err
		}
		fmt.Fprintln(output, href)
	}
	if !result.Success {
		return errors.New(result.Message)
	}
	return nil
}

func maybeUploadCLI(args []string) bool {
	if len(args) < 2 || args[1] != "upload" {
		return false
	}
	if err := runUploadCLI(args[2:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return true
}

func importedBackend(name string) string {
	switch name {
	case "github":
		return "gh"
	case "aliyun":
		return "oss"
	case "tcyun", "tencent":
		return "cos"
	case "qiniu":
		return "qn"
	case "upyun":
		return "up"
	case "smms":
		return "see"
	case "aws-s3", "aws-s3-plist", "aws-s3-plist-custom":
		return "s3"
	case "webdav", "webdavplist":
		return "dav"
	case "sftpplist":
		return "sftp"
	case "local", "localplist":
		return "local"
	case "alistplist":
		return "alist"
	case "lskyplist":
		return "lsky"
	case "advancedplist":
		return "http"
	default:
		return name
	}
}

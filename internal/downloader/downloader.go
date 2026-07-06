package downloader

import (
	"context"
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
)

type Downloader struct {
	client *http.Client
	base   *url.URL
	output string
}

const maxBodySize = 50 * 1024 * 1024

func New(baseURL, outputDir string) (*Downloader, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	return &Downloader{
		client: newHTTPClient(6),
		base:   u,
		output: outputDir,
	}, nil
}

func newHTTPClient(maxConns int) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			MaxIdleConns:          maxConns * 2,
			MaxIdleConnsPerHost:   maxConns,
			MaxConnsPerHost:       maxConns * 2,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}

func (d *Downloader) SetConcurrency(n int) {
	d.client = newHTTPClient(n)
}

func (d *Downloader) WithBase(pageURL *url.URL) *Downloader {
	return &Downloader{
		client: d.client,
		base:   pageURL,
		output: d.output,
	}
}

func (d *Downloader) OutputDir() string {
	return d.output
}

func (d *Downloader) ResolveURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	return d.base.ResolveReference(u), nil
}

func (d *Downloader) IsSameHost(u *url.URL) bool {
	return u.Hostname() == d.base.Hostname() ||
		strings.TrimPrefix(u.Hostname(), "www.") == strings.TrimPrefix(d.base.Hostname(), "www.")
}

func (d *Downloader) Fetch(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("request: %w", err)
	}
	req.Header.Set("User-Agent", "Candy/0.1.0")

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d for %s", resp.StatusCode, rawURL)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return nil, "", fmt.Errorf("read body: %w", err)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		parsed, _ := url.Parse(rawURL)
		contentType = mime.TypeByExtension(filepath.Ext(parsed.Path))
	}

	return body, contentType, nil
}

func AssetDir(contentType string) string {
	c := strings.ToLower(contentType)

	switch {
	case strings.Contains(c, "css"):
		return "assets/css"
	case strings.Contains(c, "javascript"), strings.Contains(c, "ecmascript"):
		return "assets/js"
	case strings.Contains(c, "image"):
		return "assets/images"
	case strings.Contains(c, "font"), strings.Contains(c, "woff"), strings.Contains(c, "ttf"),
		strings.Contains(c, "otf"), strings.Contains(c, "eot"):
		return "assets/fonts"
	default:
		return "assets/media"
	}
}

func (d *Downloader) SaveAsset(ctx context.Context, assetURL, localPath, contentType string) (string, error) {
	u, err := d.ResolveURL(assetURL)
	if err != nil {
		return "", err
	}

	body, ct, err := d.Fetch(ctx, u.String())
	if err != nil {
		return "", err
	}
	if contentType == "" {
		contentType = ct
	}

	relPath := filepath.Join(AssetDir(contentType), localPath)
	fullPath := filepath.Join(d.output, relPath)

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return "", fmt.Errorf("mkdir: %w", err)
	}

	if err := os.WriteFile(fullPath, body, 0o644); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}

	return relPath, nil
}

func (d *Downloader) SavePage(localPath string, body []byte) error {
	fullPath := filepath.Join(d.output, localPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	if err := os.WriteFile(fullPath, body, 0o644); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func (d *Downloader) PagePath(pageURL *url.URL) string {
	relPath := strings.TrimPrefix(pageURL.Path, "/")
	if relPath == "" {
		return "index.html"
	}
	if !strings.Contains(filepath.Ext(relPath), ".") {
		relPath = relPath + ".html"
	}
	return relPath
}

func (d *Downloader) RelPath(fromFile, toFile string) string {
	rel, err := filepath.Rel(filepath.Dir(fromFile), toFile)
	if err != nil {
		return toFile
	}
	return filepath.ToSlash(rel)
}

func (d *Downloader) AssetFilename(assetURL *url.URL) string {
	filename := filepath.Base(assetURL.Path)
	if filename == "" || filename == "." || filename == "/" {
		filename = "index"
	}

	if idx := strings.Index(filename, "?"); idx != -1 {
		filename = filename[:idx]
	}
	if idx := strings.Index(filename, "#"); idx != -1 {
		filename = filename[:idx]
	}

	ext := filepath.Ext(filename)
	if ext == "" {
		if inferred := inferExtension(assetURL.Path); inferred != "" {
			filename += "." + inferred
		}
	}

	return filename
}

func inferExtension(path string) string {
	seen := map[string]bool{}
	lower := strings.ToLower(path)
	for _, seg := range strings.Split(lower, "/") {
		seen[seg] = true
	}
	switch {
	case seen["css"] || seen["styles"] || strings.HasSuffix(lower, ".css"):
		return "css"
	case seen["js"] || seen["scripts"] || strings.HasSuffix(lower, ".js"):
		return "js"
	case seen["images"] || seen["img"]:
		return "png"
	case seen["fonts"]:
		return "woff2"
	}
	return ""
}

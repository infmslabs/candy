package scraper

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
	"github.com/infmslabs/candy/internal/downloader"
)

type Config struct {
	TargetURL string
	Parallel  int
	Sitemap   bool
	OutputDir string
}

const minParallel = 1

type Scraper struct {
	cfg Config
	dl  *downloader.Downloader
}

func (s *Scraper) workers() int {
	n := s.cfg.Parallel
	if n < minParallel {
		return minParallel
	}
	return n
}

func New(cfg Config) (*Scraper, error) {
	// Ensure URL has a scheme
	if !strings.HasPrefix(cfg.TargetURL, "http://") && !strings.HasPrefix(cfg.TargetURL, "https://") {
		cfg.TargetURL = "https://" + cfg.TargetURL
	}

	parsed, err := url.Parse(cfg.TargetURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}

	outputDir := cfg.OutputDir
	if outputDir == "" {
		outputDir = filepath.Join("output", parsed.Host)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	dl, err := downloader.New(cfg.TargetURL, outputDir)
	if err != nil {
		return nil, err
	}

	dl.SetConcurrency(cfg.Parallel)

	return &Scraper{cfg: cfg, dl: dl}, nil
}

func (s *Scraper) Run(ctx context.Context) error {
	parsed, _ := url.Parse(s.cfg.TargetURL)

	var err error
	if s.cfg.Sitemap {
		err = s.scrapeSitemap(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Sitemap failed: %v\n", err)
			fmt.Fprintf(os.Stderr, "Falling back to recursive crawl.\n")
			err = s.crawl(ctx, parsed)
		}
	} else {
		fmt.Fprintf(os.Stderr, "Scraping %s\n", s.cfg.TargetURL)
		err = s.scrapePage(ctx, parsed)
	}

	if genErr := s.generateDesignDoc(); genErr != nil {
		fmt.Fprintf(os.Stderr, "DESIGN.md: %v\n", genErr)
	}

	return err
}

func (s *Scraper) scrapePage(ctx context.Context, pageURL *url.URL) error {
	fmt.Fprintf(os.Stderr, "  Fetching %s\n", pageURL.String())

	body, contentType, err := s.dl.Fetch(ctx, pageURL.String())
	if err != nil {
		return err
	}

	if !isHTML(contentType) {
		return fmt.Errorf("not an HTML page: %s", contentType)
	}

	rewritten, err := s.rewriteHTML(ctx, body, pageURL)
	if err != nil {
		return fmt.Errorf("rewrite HTML: %w", err)
	}

	localPath := s.dl.PagePath(pageURL)
	if err := s.dl.SavePage(localPath, rewritten); err != nil {
		return fmt.Errorf("save page: %w", err)
	}

	fmt.Fprintf(os.Stderr, "  Saved %s -> %s\n", pageURL.String(), filepath.Join(s.dl.OutputDir(), localPath))
	return nil
}

func (s *Scraper) crawl(ctx context.Context, seed *url.URL) error {
	fmt.Fprintf(os.Stderr, "Crawling site starting at %s\n", seed.String())

	visited := map[string]bool{}
	var mu sync.Mutex
	queue := []*url.URL{seed}
	parallel := max(s.cfg.Parallel, 1)
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	errCh := make(chan error, 256)

	for len(queue) > 0 {
		batch := queue
		queue = nil

		for _, pageURL := range batch {
			key := pageURL.String()
			mu.Lock()
			if visited[key] {
				mu.Unlock()
				continue
			}
			visited[key] = true
			mu.Unlock()

			wg.Add(1)
			go func(pu *url.URL) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				body, ct, err := s.dl.Fetch(ctx, pu.String())
				if err != nil {
					errCh <- fmt.Errorf("fetch %s: %w", pu.String(), err)
					return
				}

				if isHTML(ct) {
					links := extractLinks(body, s.dl.WithBase(pu))

					if rewritten, rerr := s.rewriteHTML(ctx, body, pu); rerr != nil {
						errCh <- fmt.Errorf("rewrite %s: %w", pu.String(), rerr)
					} else {
						body = rewritten
					}

					mu.Lock()
					for _, link := range links {
						if !visited[link.String()] {
							queue = append(queue, link)
						}
					}
					mu.Unlock()
				}

				if serr := s.dl.SavePage(s.dl.PagePath(pu), body); serr != nil {
					errCh <- fmt.Errorf("save %s: %w", pu.String(), serr)
				}
			}(pageURL)
		}
		wg.Wait()
	}

	close(errCh)

	var errs []error
	for e := range errCh {
		errs = append(errs, e)
	}

	if len(errs) > 0 {
		fmt.Fprintf(os.Stderr, "Crawl completed with %d errors:\n", len(errs))
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "  - %v\n", e)
		}
	} else {
		fmt.Fprintln(os.Stderr, "Crawl completed successfully.")
	}

	return nil
}

func isHTML(ct string) bool {
	return strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml")
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func extractLinks(body []byte, dl *downloader.Downloader) []*url.URL {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}

	seen := map[string]bool{}
	var links []*url.URL

	doc.Find("a[href]").Each(func(i int, sel *goquery.Selection) {
		href, _ := sel.Attr("href")
		if href == "" || seen[href] || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "tel:") {
			return
		}
		seen[href] = true

		u, err := dl.ResolveURL(href)
		if err == nil && dl.IsSameHost(u) {
			u.Fragment = ""
			links = append(links, u)
		}
	})

	return links
}

type asset struct {
	src         string
	contentType string // "css", "script", "img", "link"
	attr        string // "src" or "href"
}

func (s *Scraper) rewriteHTML(ctx context.Context, body []byte, pageURL *url.URL) ([]byte, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}

	pageDL := s.dl.WithBase(pageURL)
	pageFile := s.dl.PagePath(pageURL)

	var assets []asset
	dedup := map[string]bool{}
	addAsset := func(src, contentType, attr string) {
		if src == "" || dedup[src] || strings.HasPrefix(src, "data:") {
			return
		}
		dedup[src] = true
		assets = append(assets, asset{src: src, contentType: contentType, attr: attr})
	}

	doc.Find("link[rel=stylesheet]").Each(func(i int, sel *goquery.Selection) {
		href, _ := sel.Attr("href")
		addAsset(href, "css", "href")
	})

	doc.Find("script[src]").Each(func(i int, sel *goquery.Selection) {
		src, _ := sel.Attr("src")
		addAsset(src, "script", "src")
	})

	doc.Find("img[src]").Each(func(i int, sel *goquery.Selection) {
		src, _ := sel.Attr("src")
		addAsset(src, "image", "src")
	})

	doc.Find("source[srcset], source[src]").Each(func(i int, sel *goquery.Selection) {
		for _, attr := range []string{"srcset", "src"} {
			val, _ := sel.Attr(attr)
			addAsset(val, "image", attr)
		}
	})

	doc.Find("link[rel=icon], link[rel*=icon]").Each(func(i int, sel *goquery.Selection) {
		href, _ := sel.Attr("href")
		addAsset(href, "image", "href")
	})

	doc.Find("video[src], audio[src], video[poster]").Each(func(i int, sel *goquery.Selection) {
		for _, attr := range []string{"src", "poster"} {
			val, _ := sel.Attr(attr)
			addAsset(val, "media", attr)
		}
	})

	rewriteLinks(doc, pageDL, pageFile)

	s.downloadAssets(ctx, doc, assets, pageDL, pageFile)

	html, err := doc.Html()
	if err != nil {
		return nil, err
	}
	return []byte("<!DOCTYPE html>\n" + html), nil
}

func rewriteLinks(doc *goquery.Document, dl *downloader.Downloader, pageFile string) {
	doc.Find("a[href]").Each(func(i int, sel *goquery.Selection) {
		href, exists := sel.Attr("href")
		if !exists || href == "" {
			return
		}
		if strings.HasPrefix(href, "#") || strings.HasPrefix(href, "javascript:") ||
			strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "tel:") {
			return
		}

		u, err := dl.ResolveURL(href)
		if err != nil || !dl.IsSameHost(u) {
			return
		}

		u.Fragment = ""
		u.RawQuery = ""

		localPath := dl.PagePath(u)
		if localPath == pageFile {
			localPath = filepath.Base(pageFile)
		}
		localPath = dl.RelPath(pageFile, localPath)

		sel.SetAttr("href", localPath)
	})
}

func (s *Scraper) downloadAssets(ctx context.Context, doc *goquery.Document, assets []asset, dl *downloader.Downloader, pageFile string) {
	sem := make(chan struct{}, s.workers())
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, a := range assets {
		wg.Add(1)
		go func(a asset) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			assetURL, err := dl.ResolveURL(a.src)
			if err != nil || !dl.IsSameHost(assetURL) {
				return
			}

			filename := dl.AssetFilename(assetURL)
			localPath, err := dl.SaveAsset(ctx, a.src, filename, a.contentType)
			if err != nil {
				fmt.Fprintf(os.Stderr, "    Failed %s: %v\n", a.src, err)
				return
			}

			relPath := dl.RelPath(pageFile, localPath)
			mu.Lock()
			doc.Find(fmt.Sprintf("[%s=%q]", a.attr, a.src)).Each(func(i int, sel *goquery.Selection) {
				sel.SetAttr(a.attr, relPath)
			})
			mu.Unlock()

			fmt.Fprintf(os.Stderr, "    %s -> %s\n", a.src, relPath)
		}(a)
	}
	wg.Wait()
}

func (s *Scraper) scrapeSitemap(ctx context.Context) error {
	sitemapURLs := s.discoverSitemaps(ctx)
	if len(sitemapURLs) == 0 {
		return fmt.Errorf("no sitemap found at /sitemap.xml or in robots.txt")
	}

	var allURLs []string
	for _, su := range sitemapURLs {
		fmt.Fprintf(os.Stderr, "Fetching sitemap: %s\n", su)
		urls, err := s.fetchSitemapRecursive(ctx, su, 0)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Warning: %v\n", err)
			continue
		}
		allURLs = append(allURLs, urls...)
	}

	if len(allURLs) == 0 {
		return fmt.Errorf("no URLs found in any sitemap")
	}

	fmt.Fprintf(os.Stderr, "Found %d URLs across all sitemaps\n", len(allURLs))

	sem := make(chan struct{}, s.workers())
	var wg sync.WaitGroup
	errCh := make(chan error, len(allURLs))

	for _, u := range allURLs {
		wg.Add(1)
		go func(rawURL string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			pageURL, err := url.Parse(rawURL)
			if err != nil {
				errCh <- fmt.Errorf("bad URL %s: %w", rawURL, err)
				return
			}
			if err := s.scrapePage(ctx, pageURL); err != nil {
				errCh <- fmt.Errorf("page %s: %w", rawURL, err)
			}
		}(u)
	}
	wg.Wait()
	close(errCh)

	var errs []error
	for e := range errCh {
		errs = append(errs, e)
	}

	if len(errs) > 0 {
		fmt.Fprintf(os.Stderr, "Completed with %d errors:\n", len(errs))
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "  - %v\n", e)
		}
	} else {
		fmt.Fprintln(os.Stderr, "Sitemap scrape completed successfully.")
	}

	return nil
}

func (s *Scraper) discoverSitemaps(ctx context.Context) []string {
	seen := map[string]bool{}
	var urls []string

	robotsURL := strings.TrimRight(s.cfg.TargetURL, "/") + "/robots.txt"
	body, _, err := s.dl.Fetch(ctx, robotsURL)
	if err == nil {
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(strings.ToLower(line), "sitemap:") {
				u := strings.TrimSpace(line[len("sitemap:"):])
				if u != "" && !seen[u] {
					seen[u] = true
					urls = append(urls, u)
				}
			}
		}
	}

	defaultSitemap := strings.TrimRight(s.cfg.TargetURL, "/") + "/sitemap.xml"
	if !seen[defaultSitemap] {
		urls = append(urls, defaultSitemap)
	}

	return urls
}

func (s *Scraper) fetchSitemapRecursive(ctx context.Context, sitemapURL string, depth int) ([]string, error) {
	if depth > 5 {
		return nil, fmt.Errorf("sitemap nesting too deep")
	}

	body, _, err := s.dl.Fetch(ctx, sitemapURL)
	if err != nil {
		return nil, err
	}

	entries := parseSitemapXML(body)
	var allURLs []string
	var subSitemaps []string

	for _, e := range entries {
		lower := strings.TrimSpace(e)
		if lower == "" {
			continue
		}
		parsed, err := url.Parse(lower)
		if err != nil {
			continue
		}
		path := strings.ToLower(parsed.Path)
		if strings.HasSuffix(path, ".xml") {
			subSitemaps = append(subSitemaps, lower)
		} else {
			allURLs = append(allURLs, lower)
		}
	}

	for _, sub := range subSitemaps {
		fmt.Fprintf(os.Stderr, "  Sub-sitemap: %s\n", sub)
		urls, err := s.fetchSitemapRecursive(ctx, sub, depth+1)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Warning: failed sub-sitemap %s: %v\n", sub, err)
			continue
		}
		allURLs = append(allURLs, urls...)
	}

	return allURLs, nil
}

func parseSitemapXML(data []byte) []string {
	var urls []string
	decoder := xml.NewDecoder(strings.NewReader(string(data)))

	var inLoc bool
	for {
		tok, err := decoder.Token()
		if err != nil {
			break
		}

		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "loc" {
				inLoc = true
			}
		case xml.EndElement:
			if t.Name.Local == "loc" {
				inLoc = false
			}
		case xml.CharData:
			if inLoc {
				loc := strings.TrimSpace(string(t))
				if loc != "" {
					urls = append(urls, loc)
				}
			}
		}
	}
	return urls
}

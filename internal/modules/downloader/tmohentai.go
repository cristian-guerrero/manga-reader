package downloader

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TMOHentaiDownloader downloads doujinshi from https://tmohentai.app
//
// URL types:
//   - Series:  https://tmohentai.app/library/doujinshi/<id>/<slug>
//   - Reader:  https://tmohentai.app/view_uploads/<id>
//
// Each work is a single chapter: the reader page inlines every image inside
// .reader-img-wrap blocks (eager pages use src, lazy pages use data-src).
type TMOHentaiDownloader struct{}

var (
	tmohentaiOrigin        = "https://tmohentai.app"
	tmohentaiUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	tmohentaiReaderLinkRe  = regexp.MustCompile(`href="([^"]*view_uploads/\d+[^"]*)"`)
	tmohentaiTitleRe       = regexp.MustCompile(`class="tb-title"[^>]*>([^<]*)<`)
	tmohentaiDocTitleRe    = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
	tmohentaiImageBlockRe  = regexp.MustCompile(`(?s)reader-img-wrap[^>]*id="rp(\d+)"[^>]*>\s*<img([^>]*)>`)
	tmohentaiAttrRe        = regexp.MustCompile(`([a-zA-Z-]+)="([^"]*)"`)
	tmohentaiDocTitleSufix = regexp.MustCompile(`\s*-\s*Lector\s*\|\s*TMOHentai\s*$`)
)

func (d *TMOHentaiDownloader) CanHandle(url string) bool {
	return strings.Contains(url, "tmohentai.app")
}

func (d *TMOHentaiDownloader) GetSiteID() string {
	return "tmohentai"
}

func (d *TMOHentaiDownloader) GetImages(viewerURL string) (*SiteInfo, error) {
	if !strings.HasPrefix(viewerURL, "http://") && !strings.HasPrefix(viewerURL, "https://") {
		viewerURL = tmohentaiOrigin + viewerURL
	}

	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	// Series pages only link to the reader; follow that link first.
	readerURL := viewerURL
	if strings.Contains(viewerURL, "/library/") {
		seriesBody, err := tmohentaiFetch(client, viewerURL)
		if err != nil {
			return nil, err
		}
		match := tmohentaiReaderLinkRe.FindStringSubmatch(seriesBody)
		if match == nil {
			return nil, fmt.Errorf("tmohentai: no reader link found in %s", viewerURL)
		}
		readerURL = tmohentaiResolveURL(viewerURL, match[1])
	}

	body, err := tmohentaiFetch(client, readerURL)
	if err != nil {
		return nil, err
	}

	images := tmohentaiParseImages(body, readerURL)
	if len(images) == 0 {
		return nil, fmt.Errorf("tmohentai: no images found in %s", readerURL)
	}

	return &SiteInfo{
		SeriesName:    tmohentaiParseTitle(body),
		ChapterName:   "",
		Images:        images,
		SiteID:        d.GetSiteID(),
		DownloadDelay: 300 * time.Millisecond,
		Type:          "single",
	}, nil
}

func tmohentaiFetch(client *http.Client, url string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", tmohentaiUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch page: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d fetching %s", resp.StatusCode, url)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read body: %w", err)
	}
	return string(body), nil
}

// tmohentaiParseImages extracts every reader image in page order. Lazy pages
// carry the real URL in data-src, eager pages only have src.
func tmohentaiParseImages(body, readerURL string) []ImageDownload {
	type rawImage struct {
		page int
		url  string
	}
	var raw []rawImage

	for _, block := range tmohentaiImageBlockRe.FindAllStringSubmatch(body, -1) {
		page, err := strconv.Atoi(block[1])
		if err != nil {
			continue
		}

		src := ""
		for _, attr := range tmohentaiAttrRe.FindAllStringSubmatch(block[2], -1) {
			name := strings.ToLower(attr[1])
			if name == "data-src" {
				src = attr[2]
				break
			}
			if name == "src" && src == "" {
				src = attr[2]
			}
		}
		if src == "" {
			continue
		}

		raw = append(raw, rawImage{page: page, url: tmohentaiResolveURL(readerURL, src)})
	}

	sort.Slice(raw, func(i, j int) bool { return raw[i].page < raw[j].page })

	headers := map[string]string{
		"User-Agent": tmohentaiUserAgent,
		"Referer":    readerURL,
		"Accept":     "image/webp,image/apng,image/*,*/*;q=0.8",
	}

	images := make([]ImageDownload, 0, len(raw))
	for i, r := range raw {
		ext := "webp"
		if idx := strings.LastIndex(r.url, "."); idx != -1 {
			if e := r.url[idx+1:]; e != "" && !strings.Contains(e, "/") {
				ext = e
			}
		}
		images = append(images, ImageDownload{
			URL:      r.url,
			Filename: fmt.Sprintf("%03d.%s", i+1, ext),
			Index:    i,
			Headers:  headers,
		})
	}
	return images
}

// tmohentaiParseTitle prefers the reader header title, then falls back to the
// document title without the " - Lector | TMOHentai" suffix.
func tmohentaiParseTitle(body string) string {
	if match := tmohentaiTitleRe.FindStringSubmatch(body); match != nil {
		if title := strings.TrimSpace(html.UnescapeString(match[1])); title != "" {
			return title
		}
	}
	if match := tmohentaiDocTitleRe.FindStringSubmatch(body); match != nil {
		title := strings.TrimSpace(html.UnescapeString(match[1]))
		title = tmohentaiDocTitleSufix.ReplaceAllString(title, "")
		if title != "" {
			return title
		}
	}
	return "Unknown Series"
}

// tmohentaiResolveURL turns a relative, protocol-relative or absolute URL into
// an absolute one based on the page it was found in.
func tmohentaiResolveURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	switch {
	case strings.HasPrefix(ref, "http://"), strings.HasPrefix(ref, "https://"):
		return ref
	case strings.HasPrefix(ref, "//"):
		return "https:" + ref
	case strings.HasPrefix(ref, "/"):
		return tmohentaiOrigin + ref
	default:
		if idx := strings.LastIndex(base, "/"); idx != -1 {
			return base[:idx+1] + ref
		}
		return tmohentaiOrigin + "/" + ref
	}
}

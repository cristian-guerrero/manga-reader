package downloader

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"manga-visor/internal/utils"
)

type SubManhwaDownloader struct{}

func (d *SubManhwaDownloader) CanHandle(url string) bool {
	return strings.Contains(url, "submanhwa.com")
}

func (d *SubManhwaDownloader) GetSiteID() string {
	return "submanhwa"
}

func (d *SubManhwaDownloader) GetImages(viewerURL string) (*SiteInfo, error) {
	// Example URLs:
	// Chapter: https://submanhwa.com/serie/boku-no-kokoro-no-yabai-yatsu/185.00
	// Series:  https://submanhwa.com/serie/boku-no-kokoro-no-yabai-yatsu

	parts := strings.Split(strings.TrimSuffix(viewerURL, "/"), "/")
	// Domain is parts[2], "serie" is parts[3], slug is parts[4], chapter is parts[5] (optional)
	isChapter := len(parts) > 5 && parts[3] == "serie"

	client := &http.Client{
		Timeout: 30 * time.Second,
	}
	req, _ := http.NewRequest("GET", viewerURL, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0")
	req.Header.Set("Referer", "https://submanhwa.com/")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status code %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)

	if !isChapter {
		return d.parseSeries(bodyStr, viewerURL)
	}

	seriesName, chapterName := parseChapterNames(bodyStr, viewerURL)

	var images []ImageDownload
	// <img class="img-responsive" src="..." data-src='https://w1.submanhwa.com/file/submanhwa/003097420203.png' alt='...'/>
	reImages := regexp.MustCompile(`(?s)<img[^>]+data-src=['"]([^'"]+)['"]`)
	matches := reImages.FindAllStringSubmatch(bodyStr, -1)

	for i, match := range matches {
		imageURL := match[1]
		ext := ".jpg"
		if dotIdx := strings.LastIndex(imageURL, "."); dotIdx != -1 {
			ext = imageURL[dotIdx:]
			if qIdx := strings.Index(ext, "?"); qIdx != -1 {
				ext = ext[:qIdx]
			}
		}

		images = append(images, ImageDownload{
			URL:      imageURL,
			Filename: fmt.Sprintf("%03d%s", i+1, ext),
			Index:    i,
			Headers: map[string]string{
				"Referer":         viewerURL,
				"User-Agent":      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0",
				"Accept":          "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8",
				"Accept-Language": "es-ES,es;q=0.9,en;q=0.8",
				"Cache-Control":   "no-cache",
				"Connection":      "keep-alive",
				"Sec-Fetch-Dest":  "image",
				"Sec-Fetch-Mode":  "no-cors",
				"Sec-Fetch-Site":  "cross-site",
			},
		})
	}

	return &SiteInfo{
		SeriesName:    seriesName,
		ChapterName:   chapterName,
		Images:        images,
		SiteID:        "submanhwa",
		DownloadDelay: 500 * time.Millisecond,
		Type:          "single",
	}, nil
}

// parseChapterNames extracts the series and chapter names of a chapter page, which
// become the download folders (<site>/<series>/<chapter>).
//
// The JSON-LD breadcrumb is authoritative:
//
//	{"@type":"BreadcrumbList","itemListElement":[
//	  {"name":"SubManhwa"},{"name":"Mi Novia ha sido Entrenada - NOVELA"},{"name":"Capítulo 53"}]}
//
// The <title> tag is only a fallback for pages without it.
func parseChapterNames(bodyStr, viewerURL string) (string, string) {
	seriesName := "Unknown"
	chapterName := "Chapter"

	if names := subManhwaBreadcrumbNames(bodyStr); len(names) >= 3 {
		return strings.TrimSpace(names[len(names)-2]), strings.TrimSpace(names[len(names)-1])
	}

	reTitle := regexp.MustCompile(`(?s)<title>\s*(.*?)\s*</title>`)
	match := reTitle.FindStringSubmatch(bodyStr)
	if len(match) > 1 {
		title := html.UnescapeString(strings.TrimSpace(match[1]))
		// Drop the site suffix ("... en Español | SubManhwa").
		for _, sep := range []string{" | SubManhwa", " - Submanhwa.com", " - SubManhwa.com"} {
			if idx := strings.Index(title, sep); idx != -1 {
				title = strings.TrimSpace(title[:idx])
				break
			}
		}

		lower := strings.ToLower(title)
		idx := subManhwaChapterMarker(lower)
		if idx == -1 {
			seriesName = title
		} else {
			seriesName = strings.TrimSpace(title[:idx])
			chapterPart := title[idx:]
			lowerPart := strings.ToLower(chapterPart)
			// Cut everything after the number ("Capítulo 53 en Español", "capitulo 185.00 manhwa").
			cut := -1
			for _, stop := range []string{" en español", " manhwa", " en "} {
				if i := strings.Index(lowerPart, stop); i != -1 && (cut == -1 || i < cut) {
					cut = i
				}
			}
			if cut > 0 {
				chapterPart = chapterPart[:cut]
			}
			if trimmed := strings.TrimSpace(chapterPart); trimmed != "" {
				chapterName = trimmed
			}
		}
	}

	// Last resort: build "Capítulo <n>" from the URL, e.g. .../slug/53.
	if chapterName == "Chapter" {
		if parts := strings.Split(strings.TrimSuffix(viewerURL, "/"), "/"); len(parts) > 0 {
			if last := parts[len(parts)-1]; last != "" && last != "serie" {
				chapterName = "Capítulo " + last
			}
		}
	}

	return seriesName, chapterName
}

// subManhwaChapterMarker returns the index of "capitulo"/"capítulo" (the page may
// use either spelling), or -1.
func subManhwaChapterMarker(lowerTitle string) int {
	if idx := strings.Index(lowerTitle, "capitulo"); idx != -1 {
		return idx
	}
	return strings.Index(lowerTitle, "capítulo")
}

var reSubManhwaLDJSON = regexp.MustCompile(`(?s)<script[^>]*type="application/ld\+json"[^>]*>(.*?)</script>`)

type subManhwaLDItem struct {
	Name string `json:"name"`
}

type subManhwaLDNode struct {
	Type  json.RawMessage   `json:"@type"`
	Graph []subManhwaLDNode `json:"@graph"`
	Items []subManhwaLDItem `json:"itemListElement"`
}

func (n subManhwaLDNode) isBreadcrumb() bool {
	return strings.Contains(strings.ToLower(string(n.Type)), "breadcrumblist")
}

// subManhwaBreadcrumbNames returns the labels of the JSON-LD breadcrumb, e.g.
// ["SubManhwa", "Mi Novia ha sido Entrenada - NOVELA", "Capítulo 53"].
func subManhwaBreadcrumbNames(body string) []string {
	for _, match := range reSubManhwaLDJSON.FindAllStringSubmatch(body, -1) {
		var doc subManhwaLDNode
		if err := json.Unmarshal([]byte(strings.TrimSpace(match[1])), &doc); err != nil {
			continue
		}

		nodes := append([]subManhwaLDNode{doc}, doc.Graph...)
		for _, node := range nodes {
			if !node.isBreadcrumb() {
				continue
			}
			names := make([]string, 0, len(node.Items))
			for _, item := range node.Items {
				if name := strings.TrimSpace(item.Name); name != "" {
					names = append(names, name)
				}
			}
			if len(names) >= 2 {
				return names
			}
		}
	}
	return nil
}

func (d *SubManhwaDownloader) parseSeries(bodyStr, seriesURL string) (*SiteInfo, error) {
	seriesName := "Unknown"
	reTitle := regexp.MustCompile(`(?s)<title>\s*(.*?)\s*</title>`)
	if match := reTitle.FindStringSubmatch(bodyStr); len(match) > 1 {
		title := html.UnescapeString(strings.TrimSpace(match[1]))
		// Examples:
		//   Boku no Kokoro no Yabai Yatsu   - Submanhwa.com
		//   Mi Novia ha sido Entrenada - NOVELA – Leer Manhwa en Español | SubManhwa
		// The suffix is trimmed, but " - " inside the title is kept.
		for _, sep := range []string{" – Leer ", "   - ", " | SubManhwa", " - Submanhwa.com"} {
			if idx := strings.Index(title, sep); idx != -1 {
				title = strings.TrimSpace(title[:idx])
				break
			}
		}
		if title != "" {
			seriesName = title
		}
	}

	parts := strings.Split(strings.TrimSuffix(seriesURL, "/"), "/")
	slug := parts[len(parts)-1]

	// The remaining blocks are loaded on demand through an AJAX endpoint, so the
	// inline HTML alone can miss most of the series (e.g. only the last 2 chapters).
	var chapters []ChapterInfo
	if match := reSubManhwaListURL.FindStringSubmatch(bodyStr); len(match) > 1 {
		chapters = d.fetchSubManhwaChapterList(match[1], slug)
	}

	// Keep whatever the page rendered inline (labels included) for chapters the
	// endpoint did not return, e.g. when the request fails.
	seen := make(map[string]bool, len(chapters))
	for _, c := range chapters {
		seen[c.URL] = true
	}
	for _, c := range collectSubManhwaChapters(bodyStr, slug) {
		if seen[c.URL] {
			continue
		}
		seen[c.URL] = true
		chapters = append(chapters, c)
	}

	sort.SliceStable(chapters, func(i, j int) bool {
		a, errA := strconv.ParseFloat(chapters[i].ID, 64)
		b, errB := strconv.ParseFloat(chapters[j].ID, 64)
		if errA == nil && errB == nil && a != b {
			return a < b
		}
		return utils.CompareNatural(chapters[i].ID, chapters[j].ID) < 0
	})

	return &SiteInfo{
		SeriesName: seriesName,
		Chapters:   chapters,
		SiteID:     "submanhwa",
		Type:       "series",
	}, nil
}

// reSubManhwaListURL finds the chapter list endpoint embedded in the series page:
// var C = {"url":"https://submanhwa.com/lista-capitulos/serie/10790", ...};
// Only the path is captured so the request can be pointed at a test server.
var reSubManhwaListURL = regexp.MustCompile(`https://submanhwa\.com(/lista-capitulos/serie/\d+)`)

// subManhwaOrigin is the site origin, overridable in tests.
var subManhwaOrigin = "https://submanhwa.com"

// subManhwaListPageSize is the maximum page size the endpoint accepts.
const subManhwaListPageSize = 200

type subManhwaChapterPage struct {
	OK     bool   `json:"ok"`
	HTML   string `json:"html"`
	Total  int    `json:"total"`
	Offset int    `json:"offset"`
	Mas    bool   `json:"mas"`
}

// fetchSubManhwaChapterList walks every page of the chapter list endpoint and
// returns all chapters in ascending order.
func (d *SubManhwaDownloader) fetchSubManhwaChapterList(listPath, slug string) []ChapterInfo {
	client := &http.Client{Timeout: 30 * time.Second}

	var all []ChapterInfo
	offset := 0
	for page := 0; page < 100; page++ {
		url := fmt.Sprintf("%s%s?orden=asc&vol=0&dl=0&up=0&offset=%d&limit=%d",
			subManhwaOrigin, listPath, offset, subManhwaListPageSize)

		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			break
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0")
		req.Header.Set("Referer", "https://submanhwa.com/")
		req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")

		resp, err := client.Do(req)
		if err != nil {
			break
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			break
		}

		var payload subManhwaChapterPage
		if err := json.Unmarshal(body, &payload); err != nil || !payload.OK {
			break
		}

		found := collectSubManhwaChapters(payload.HTML, slug)
		if len(found) == 0 {
			break
		}
		all = append(all, found...)

		if !payload.Mas || payload.Offset <= offset {
			break
		}
		offset = payload.Offset
	}

	return all
}

// collectSubManhwaChapters extracts chapter links from a series page or from the
// HTML fragment returned by the chapter list endpoint.
func collectSubManhwaChapters(body, slug string) []ChapterInfo {
	pattern := fmt.Sprintf(`href="(https://submanhwa\.com/serie/%s/([\d.]+))"`, regexp.QuoteMeta(slug))
	reChapters := regexp.MustCompile(pattern)

	var chapters []ChapterInfo
	seen := make(map[string]bool)
	for _, match := range reChapters.FindAllStringSubmatch(body, -1) {
		url := match[1]
		if seen[url] {
			continue
		}
		seen[url] = true

		chapterID := match[2]
		chapters = append(chapters, ChapterInfo{
			ID:   chapterID,
			URL:  url,
			Name: subManhwaChapterLabel(body, url, chapterID),
		})
	}
	return chapters
}

var reSubManhwaTags = regexp.MustCompile(`<[^>]+>`)

// subManhwaChapterLabel reads the chapter title ("Capítulo 12 — Nombre"), falling
// back to "Capítulo <id>" when the label is not present.
func subManhwaChapterLabel(body, url, chapterID string) string {
	reLabel := regexp.MustCompile(`(?s)<a class="lc-t" href="` + regexp.QuoteMeta(url) + `"[^>]*>(.*?)</a>`)
	if match := reLabel.FindStringSubmatch(body); len(match) > 1 {
		label := html.UnescapeString(reSubManhwaTags.ReplaceAllString(match[1], ""))
		label = strings.Join(strings.Fields(label), " ")
		if label != "" {
			return label
		}
	}
	return "Capítulo " + chapterID
}

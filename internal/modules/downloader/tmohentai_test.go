package downloader

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const tmohentaiTestID = "19226"

// tmohentaiReaderHTML mimics the reader page: eager pages expose the URL in
// src, lazy pages only in data-src, and blocks are not guaranteed to be in
// page order in the markup.
func tmohentaiReaderHTML(pages int) string {
	var b strings.Builder
	b.WriteString(`<html><head><title>Work title - Author - Lector | TMOHentai</title></head><body>
<div class="tb-toolbar"><a class="tb-back" href="/library/doujinshi/` + tmohentaiTestID + `/work-title">Volver</a>
<div class="tb-title">Work title - Author</div></div>
<div id="reader-wrap">`)

	for i := pages; i >= 1; i-- {
		if i%2 == 0 {
			fmt.Fprintf(&b, `
<div class="reader-img-wrap" id="rp%d" data-page="%d">
    <img
        data-src="https://storage.tmohentai.app/mangas/%s/%d.webp"
        loading="lazy"
        alt="Página %d"
        onerror="imgPageError(this)"
    >
</div>`, i, i, tmohentaiTestID, i, i)
		} else {
			fmt.Fprintf(&b, `
<div class="reader-img-wrap" id="rp%d" data-page="%d">
    <img
        src="https://storage.tmohentai.app/mangas/%s/%d.webp"
        loading="eager"
        alt="Página %d"
    >
</div>`, i, i, tmohentaiTestID, i, i)
		}
	}

	b.WriteString(`
</div></body></html>`)
	return b.String()
}

// startTMOHentaiServer serves a series page and a reader page, and points
// tmohentaiOrigin at itself so relative links resolve to the test server.
func startTMOHentaiServer(t *testing.T, readerHTML string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/library/"):
			w.Write([]byte(`<html><head><title>Work title | TMOHentai</title></head><body>
<h1 id="md-title">Work title</h1>
<a href="/view_uploads/` + tmohentaiTestID + `">Leer</a>
</body></html>`))
		case strings.HasPrefix(r.URL.Path, "/view_uploads/"):
			w.Write([]byte(readerHTML))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	oldOrigin := tmohentaiOrigin
	tmohentaiOrigin = server.URL
	t.Cleanup(func() { tmohentaiOrigin = oldOrigin })

	return server
}

// TestTMOHentaiGetImages_ReaderURL verifies images come back in page order
// with the title, headers and single-work type.
func TestTMOHentaiGetImages_ReaderURL(t *testing.T) {
	startTMOHentaiServer(t, tmohentaiReaderHTML(6))

	info, err := (&TMOHentaiDownloader{}).GetImages(tmohentaiOrigin + "/view_uploads/" + tmohentaiTestID)
	if err != nil {
		t.Fatalf("GetImages returned error: %v", err)
	}

	if info.SeriesName != "Work title - Author" {
		t.Errorf("SeriesName = %q", info.SeriesName)
	}
	if info.Type != "single" || info.SiteID != "tmohentai" {
		t.Errorf("Type/SiteID = %q/%q", info.Type, info.SiteID)
	}
	if info.ChapterName != "" {
		t.Errorf("ChapterName = %q, want empty so no subfolder is created", info.ChapterName)
	}
	if len(info.Images) != 6 {
		t.Fatalf("images = %d, want 6", len(info.Images))
	}
	for i, img := range info.Images {
		want := fmt.Sprintf("https://storage.tmohentai.app/mangas/%s/%d.webp", tmohentaiTestID, i+1)
		if img.URL != want {
			t.Errorf("image %d URL = %q, want %q", i, img.URL, want)
		}
		if img.Filename != fmt.Sprintf("%03d.webp", i+1) {
			t.Errorf("image %d Filename = %q", i, img.Filename)
		}
		if img.Headers["Referer"] == "" {
			t.Errorf("image %d missing Referer header", i)
		}
	}
}

// TestTMOHentaiGetImages_SeriesURL verifies series pages are followed through
// their view_uploads link.
func TestTMOHentaiGetImages_SeriesURL(t *testing.T) {
	startTMOHentaiServer(t, tmohentaiReaderHTML(3))

	info, err := (&TMOHentaiDownloader{}).GetImages(
		tmohentaiOrigin + "/library/doujinshi/" + tmohentaiTestID + "/work-title")
	if err != nil {
		t.Fatalf("GetImages returned error: %v", err)
	}
	if len(info.Images) != 3 {
		t.Fatalf("images = %d, want 3", len(info.Images))
	}
}

// TestTMOHentaiGetImages_NoImages covers reader pages without image blocks.
func TestTMOHentaiGetImages_NoImages(t *testing.T) {
	startTMOHentaiServer(t, `<html><body><div class="tb-title">Empty</div></body></html>`)

	_, err := (&TMOHentaiDownloader{}).GetImages(tmohentaiOrigin + "/view_uploads/" + tmohentaiTestID)
	if err == nil {
		t.Fatal("expected error for page without images, got nil")
	}
}

// TestTMOHentaiParseTitle_Fallback checks the document title fallback strips
// the reader suffix when the header title is missing.
func TestTMOHentaiParseTitle_Fallback(t *testing.T) {
	got := tmohentaiParseTitle(`<title>Some Work - Author - Lector | TMOHentai</title>`)
	if got != "Some Work - Author" {
		t.Errorf("title = %q", got)
	}
	if got := tmohentaiParseTitle(`<html></html>`); got != "Unknown Series" {
		t.Errorf("title = %q, want Unknown Series", got)
	}
}

// TestTMOHentaiResolveURL covers the absolute, protocol-relative and relative
// forms the site uses for storage URLs.
func TestTMOHentaiResolveURL(t *testing.T) {
	cases := []struct {
		ref  string
		want string
	}{
		{"https://storage.tmohentai.app/mangas/1/1.webp", "https://storage.tmohentai.app/mangas/1/1.webp"},
		{"//storage2.tmohentai.app/mangas/1/1.webp", "https://storage2.tmohentai.app/mangas/1/1.webp"},
		{"/storage/mangas/1/1.webp", "https://tmohentai.app/storage/mangas/1/1.webp"},
		{"1.webp", "https://tmohentai.app/view_uploads/1.webp"},
	}
	for _, tc := range cases {
		if got := tmohentaiResolveURL("https://tmohentai.app/view_uploads/1", tc.ref); got != tc.want {
			t.Errorf("resolve(%q) = %q, want %q", tc.ref, got, tc.want)
		}
	}
}

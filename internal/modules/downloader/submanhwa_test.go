package downloader

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const subManhwaTestSlug = "mi-novia-ha-sido-entrenada-novela-2"

// subManhwaRow builds one chapter row like the ones returned by the site.
func subManhwaRow(id, title string) string {
	url := fmt.Sprintf("https://submanhwa.com/serie/%s/%s", subManhwaTestSlug, id)
	return fmt.Sprintf(`<div class="lc-row" id="chapter-card-1" data-num="%s">
    <a class="lc-n" href="%s">%s</a>
    <div class="lc-info">
    <a class="lc-t" href="%s">Capítulo %s<span class="lc-name"> — %s</span></a>
    </div>
</div>`, id, url, id, url, id, title)
}

// subManhwaSeriesHTML mimics a series page where only the last block of chapters
// is rendered inline (the rest is loaded through the AJAX endpoint).
func subManhwaSeriesHTML(withListEndpoint bool) string {
	body := fmt.Sprintf(`<title>Mi Novia ha sido Entrenada - NOVELA   - Submanhwa.com</title>
<a class="sr-btn primary" href="https://submanhwa.com/serie/%s/0.1"><b>Capítulo 0.1</b></a>
<div class="lc-row" data-num="302"><a class="lc-t" href="https://submanhwa.com/serie/%s/302">Capítulo 302<span class="lc-name"> — Epilogo</span></a></div>
<div class="lc-row" data-num="301"><a class="lc-t" href="https://submanhwa.com/serie/%s/301">Capítulo 301<span class="lc-name"> — Final</span></a></div>`,
		subManhwaTestSlug, subManhwaTestSlug, subManhwaTestSlug)

	if withListEndpoint {
		body += fmt.Sprintf(`<script>var C = {"url":"https://submanhwa.com/lista-capitulos/serie/10790","manga":10790,"bloque":3,"offset":2,"total":2};</script>`)
	}
	return body
}

// startSubManhwaListServer serves two pages of chapters: 0.1-1 then 2-3.
func startSubManhwaListServer(t *testing.T, fail bool) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lista-capitulos/serie/10790" {
			http.NotFound(w, r)
			return
		}
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}

		offset := 0
		fmt.Sscanf(r.URL.Query().Get("offset"), "%d", &offset)

		var (
			html  string
			next  int
			more  bool
			total = 303
		)
		switch offset {
		case 0:
			html = subManhwaRow("0.1", "Introducción") + subManhwaRow("1", "Primer capitulo")
			next, more = 2, true
		case 2:
			html = subManhwaRow("2", "Segundo capitulo") + subManhwaRow("3", "Tercer capitulo")
			next, more = 4, false
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "html": html, "total": total, "offset": next, "mas": more,
		})
	}))
	t.Cleanup(server.Close)

	oldOrigin := subManhwaOrigin
	subManhwaOrigin = server.URL
	t.Cleanup(func() { subManhwaOrigin = oldOrigin })

	return server
}

func chapterIDs(info *SiteInfo) []string {
	ids := make([]string, 0, len(info.Chapters))
	for _, c := range info.Chapters {
		ids = append(ids, c.ID)
	}
	return ids
}

// TestSubManhwaParseSeries_LoadsEveryBlock verifies that the paginated AJAX list
// is followed so all chapters are returned, not only the inline block.
func TestSubManhwaParseSeries_LoadsEveryBlock(t *testing.T) {
	startSubManhwaListServer(t, false)

	info, err := (&SubManhwaDownloader{}).parseSeries(
		subManhwaSeriesHTML(true),
		"https://submanhwa.com/serie/"+subManhwaTestSlug,
	)
	if err != nil {
		t.Fatalf("parseSeries returned error: %v", err)
	}

	want := []string{"0.1", "1", "2", "3", "301", "302"}
	got := chapterIDs(info)
	if len(got) != len(want) {
		t.Fatalf("chapters = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("chapters = %v, want %v", got, want)
		}
	}

	if info.SeriesName != "Mi Novia ha sido Entrenada - NOVELA" {
		t.Errorf("SeriesName = %q", info.SeriesName)
	}
	if info.Type != "series" || info.SiteID != "submanhwa" {
		t.Errorf("Type/SiteID = %q/%q", info.Type, info.SiteID)
	}
	if got := info.Chapters[0].Name; got != "Capítulo 0.1 — Introducción" {
		t.Errorf("first chapter name = %q", got)
	}
	if got := info.Chapters[5].Name; got != "Capítulo 302 — Epilogo" {
		t.Errorf("last chapter name = %q", got)
	}
}

// TestSubManhwaParseSeries_ListFallsBack verifies that a failing endpoint still
// yields the chapters rendered inline in the page.
func TestSubManhwaParseSeries_ListFallsBack(t *testing.T) {
	startSubManhwaListServer(t, true)

	info, err := (&SubManhwaDownloader{}).parseSeries(
		subManhwaSeriesHTML(true),
		"https://submanhwa.com/serie/"+subManhwaTestSlug,
	)
	if err != nil {
		t.Fatalf("parseSeries returned error: %v", err)
	}

	want := []string{"0.1", "301", "302"}
	got := chapterIDs(info)
	if len(got) != len(want) {
		t.Fatalf("chapters = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("chapters = %v, want %v", got, want)
		}
	}
}

// TestParseChapterNames verifies the download folder names come from the
// JSON-LD breadcrumb instead of the noisy <title> tag.
func TestParseChapterNames(t *testing.T) {
	const jsonLD = `<script type="application/ld+json">{"@context":"https://schema.org","@type":"BreadcrumbList","itemListElement":[{"@type":"ListItem","position":1,"name":"SubManhwa","item":"https://submanhwa.com"},{"@type":"ListItem","position":2,"name":"Mi Novia ha sido Entrenada - NOVELA","item":"https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2"},{"@type":"ListItem","position":3,"name":"Capítulo 53","item":"https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2/53"}]}</script>`

	cases := []struct {
		name string
		body string
		url  string
		want []string // series, chapter
	}{
		{
			name: "json-ld breadcrumb wins",
			body: jsonLD + `<title>Mi Novia ha sido Entrenada - NOVELA Capítulo 53 en Español | SubManhwa</title>`,
			url:  "https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2/53",
			want: []string{"Mi Novia ha sido Entrenada - NOVELA", "Capítulo 53"},
		},
		{
			name: "title fallback with accent and site suffix",
			body: `<title>Mi Novia ha sido Entrenada - NOVELA Capítulo 53 en Español | SubManhwa</title>`,
			url:  "https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2/53",
			want: []string{"Mi Novia ha sido Entrenada - NOVELA", "Capítulo 53"},
		},
		{
			name: "legacy title format",
			body: `<title>Boku no Kokoro no Yabai Yatsu capitulo 185.00 manhwa</title>`,
			url:  "https://submanhwa.com/serie/boku-no-kokoro-no-yabai-yatsu/185.00",
			want: []string{"Boku no Kokoro no Yabai Yatsu", "capitulo 185.00"},
		},
		{
			name: "chapter name from url when title has no chapter",
			body: `<title>Mi Novia ha sido Entrenada - NOVELA | SubManhwa</title>`,
			url:  "https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2/53",
			want: []string{"Mi Novia ha sido Entrenada - NOVELA", "Capítulo 53"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			series, chapter := parseChapterNames(tc.body, tc.url)
			if series != tc.want[0] || chapter != tc.want[1] {
				t.Errorf("got (%q, %q), want (%q, %q)", series, chapter, tc.want[0], tc.want[1])
			}
		})
	}
}

// TestSubManhwaParseSeries_SeriesName verifies the site suffix is trimmed from
// the series title while inner dashes are preserved.
func TestSubManhwaParseSeries_SeriesName(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"Mi Novia ha sido Entrenada - NOVELA – Leer Manhwa en Español | SubManhwa", "Mi Novia ha sido Entrenada - NOVELA"},
		{"Boku no Kokoro no Yabai Yatsu   - Submanhwa.com", "Boku no Kokoro no Yabai Yatsu"},
	}

	for _, tc := range cases {
		info, err := (&SubManhwaDownloader{}).parseSeries(
			"<title>"+tc.title+"</title>",
			"https://submanhwa.com/serie/some-slug",
		)
		if err != nil {
			t.Fatalf("parseSeries(%q) returned error: %v", tc.title, err)
		}
		if info.SeriesName != tc.want {
			t.Errorf("SeriesName = %q, want %q", info.SeriesName, tc.want)
		}
	}
}

// TestSubManhwaParseSeries_WithoutListEndpoint covers pages that render every
// chapter inline (no AJAX loader).
func TestSubManhwaParseSeries_WithoutListEndpoint(t *testing.T) {
	info, err := (&SubManhwaDownloader{}).parseSeries(
		subManhwaSeriesHTML(false),
		"https://submanhwa.com/serie/"+subManhwaTestSlug,
	)
	if err != nil {
		t.Fatalf("parseSeries returned error: %v", err)
	}

	if got := len(info.Chapters); got != 3 {
		t.Fatalf("chapters = %d, want 3", got)
	}
}

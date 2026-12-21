//go:build integration
// +build integration

// Este archivo contiene tests de integración que requieren conexión a internet.
// Para ejecutarlos, usa: go test -tags=integration ./internal/modules/downloader

package downloader

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestIntegration_FetchMangaInfo_Hitomi verifica que FetchMangaInfo funcione con URLs reales de Hitomi
// NOTA: Estos tests requieren conexión a internet y pueden fallar si:
// - No hay conexión a internet
// - Las URLs de ejemplo ya no existen
// - El sitio cambió su estructura
func TestIntegration_FetchMangaInfo_Hitomi(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URLs de ejemplo de los comentarios
	testURLs := []string{
		"https://hitomi.la/galleries/12345.html", // URL de ejemplo del código
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "hitomi.la" {
				t.Errorf("Expected SiteID 'hitomi.la', got %q", info.SiteID)
			}

			if info.Type == "single" {
				if len(info.Images) == 0 {
					t.Error("Expected at least one image")
				}
				if info.SeriesName == "" {
					t.Error("Expected SeriesName to be set")
				}
			} else if info.Type == "series" {
				if len(info.Chapters) == 0 {
					t.Error("Expected at least one chapter")
				}
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_MangaDex verifica que FetchMangaInfo funcione con URLs reales de MangaDex
func TestIntegration_FetchMangaInfo_MangaDex(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URL de ejemplo del código: https://mangadex.org/chapter/d8176d81-0f14-4d5a-9d0b-fc56b3933cce
	// Nota: Esta URL puede no existir, así que el test puede fallar
	testURLs := []string{
		"https://mangadex.org/chapter/d8176d81-0f14-4d5a-9d0b-fc56b3933cce",
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "mangadex.org" {
				t.Errorf("Expected SiteID 'mangadex.org', got %q", info.SiteID)
			}

			if info.Type == "single" {
				if len(info.Images) == 0 {
					t.Error("Expected at least one image")
				}
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_NHentai verifica que FetchMangaInfo funcione con URLs reales de NHentai
func TestIntegration_FetchMangaInfo_NHentai(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URL de ejemplo del código: https://nhentai.net/g/12345/
	// Nota: Esta URL puede no existir, así que el test puede fallar
	testURLs := []string{
		"https://nhentai.net/g/12345/",
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "nhentai.net" {
				t.Errorf("Expected SiteID 'nhentai.net', got %q", info.SiteID)
			}

			if len(info.Images) == 0 {
				t.Error("Expected at least one image")
			}

			if info.SeriesName == "" {
				t.Error("Expected SeriesName to be set")
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_ManhwaWeb verifica que FetchMangaInfo funcione con URLs reales de ManhwaWeb
func TestIntegration_FetchMangaInfo_ManhwaWeb(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URLs de ejemplo del código (tolerantes) + URLs reales estrictas que cubren
	// el capítulo con versión especial ("46_01") que antes devolvía 404
	testCases := []struct {
		url    string
		strict bool
	}{
		{url: "https://manhwaweb.com/manhwa/slug"},       // Serie
		{url: "https://manhwaweb.com/leer/slug"},         // Capítulo
		{url: "https://manhwaweb.com/chapters/see/slug"}, // Capítulo alternativo
		{
			url:    "https://www.manhwaweb.com/leer/My_girlfriend_has_already_done_teaching_1768215801769-46_01",
			strict: true,
		},
		{
			url:    "https://www.manhwaweb.com/manhwa/My_girlfriend_has_already_done_teaching_1768215801769",
			strict: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(tc.url)
			if err != nil {
				if tc.strict {
					t.Fatalf("Error fetching %s: %v", tc.url, err)
				}
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", tc.url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "manhwaweb" {
				t.Errorf("Expected SiteID 'manhwaweb', got %q", info.SiteID)
			}

			if tc.strict {
				if info.Type == "series" {
					if len(info.Chapters) == 0 {
						t.Error("Expected at least one chapter")
					}
				} else if len(info.Images) == 0 {
					t.Error("Expected at least one image")
				}
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_ZonaTMO verifica que FetchMangaInfo funcione con URLs reales de ZonaTMO
func TestIntegration_FetchMangaInfo_ZonaTMO(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URL de ejemplo del código
	testURLs := []string{
		"https://zonatmo.com/view_uploads/12345",
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "zonatmo" {
				t.Errorf("Expected SiteID 'zonatmo', got %q", info.SiteID)
			}

			if info.Type == "single" && len(info.Images) == 0 {
				t.Error("Expected at least one image for single type")
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_Manga18 verifica que FetchMangaInfo funcione con URLs reales de Manga18
func TestIntegration_FetchMangaInfo_Manga18(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URLs de ejemplo del código
	testURLs := []string{
		"https://manga18.club/manhwa/soeun",                 // Serie
		"https://manga18.club/manhwa/soeun/chap-79",         // Capítulo
		"https://manga18.club/manhwa/so-eun-raw/42",         // Capítulo alternativo
		"https://manga18.club/manhwa/so-eun-raw/chapter-80", // Capítulo alternativo
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "manga18.club" {
				t.Errorf("Expected SiteID 'manga18.club', got %q", info.SiteID)
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_Comics18 verifica que FetchMangaInfo funcione con URLs reales de Comics18
func TestIntegration_FetchMangaInfo_Comics18(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URL de ejemplo del código: https://comics18.org/the-breakfast/
	testURLs := []string{
		"https://comics18.org/the-breakfast/",
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "comics18.org" {
				t.Errorf("Expected SiteID 'comics18.org', got %q", info.SiteID)
			}

			if len(info.Images) == 0 {
				t.Error("Expected at least one image")
			}
		})
	}
}

// TestIntegration_FetchMangaInfo_LHentai verifica que FetchMangaInfo funcione con URLs reales de lhentai
func TestIntegration_FetchMangaInfo_LHentai(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URL de ejemplo proporcionada por el usuario: https://lhentai.com/g/49486
	testURLs := []string{
		"https://lhentai.com/g/49486",
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Logf("Error fetching %s (may be expected if URL doesn't exist or site blocks bots): %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "lhentai.com" {
				t.Errorf("Expected SiteID 'lhentai.com', got %q", info.SiteID)
			}

			if len(info.Images) == 0 {
				t.Error("Expected at least one image")
			}

			t.Logf("Successfully fetched gallery: %s with %d images", info.SeriesName, len(info.Images))
		})
	}
}

// TestIntegration_FetchMangaInfo_IMHentaiTo verifica que FetchMangaInfo funcione con URLs reales de imhentai.to
func TestIntegration_FetchMangaInfo_IMHentaiTo(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	testURLs := []string{
		"https://imhentai.to/g/684023/", // webp gallery
		"https://imhentai.to/g/100000/", // jpg gallery
	}

	for _, url := range testURLs {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Errorf("Error fetching %s: %v", url, err)
				return
			}

			if info == nil {
				t.Error("Got nil SiteInfo")
				return
			}

			if info.SiteID != "imhentai.to" {
				t.Errorf("Expected SiteID 'imhentai.to', got %q", info.SiteID)
			}

			if info.SeriesName == "" {
				t.Error("Expected SeriesName to be set")
			}

			if len(info.Images) == 0 {
				t.Fatal("Expected at least one image")
			}

			first := info.Images[0]
			if !strings.HasPrefix(first.URL, "https://") || !strings.Contains(first.URL, "/galleries/") {
				t.Errorf("Unexpected image URL %q", first.URL)
			}

			// Verify the first image is really downloadable.
			resp, err := http.Head(first.URL)
			if err != nil {
				t.Fatalf("HEAD %s failed: %v", first.URL, err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("Image URL returned status %d", resp.StatusCode)
			}

			t.Logf("Successfully fetched gallery: %s with %d images (%s)", info.SeriesName, len(info.Images), first.URL)
		})
	}
}

// TestIntegration_FetchMangaInfo_SubManhwa verifica que FetchMangaInfo liste todos
// los capitulos de una serie. La pagina solo pinta el ultimo bloque de capitulos
// en el HTML y el resto se carga por AJAX, asi que un scraping superficial
// devuelve muy pocos capitulos.
func TestIntegration_FetchMangaInfo_SubManhwa(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	testCases := []struct {
		url         string
		minChapters int
	}{
		{url: "https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2", minChapters: 300},
		{url: "https://submanhwa.com/serie/boku-no-kokoro-no-yabai-yatsu", minChapters: 1},
	}

	for _, tc := range testCases {
		t.Run(tc.url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(tc.url)
			if err != nil {
				t.Fatalf("Error fetching %s: %v", tc.url, err)
			}

			if info == nil {
				t.Fatal("Got nil SiteInfo")
			}

			if info.Type != "series" {
				t.Fatalf("Expected series type, got %q", info.Type)
			}
			if info.SiteID != "submanhwa" {
				t.Errorf("Expected SiteID 'submanhwa', got %q", info.SiteID)
			}
			if len(info.Chapters) < tc.minChapters {
				t.Errorf("Got %d chapters, expected at least %d", len(info.Chapters), tc.minChapters)
			}

			// Chapters must come ordered from first to last (0.1, 1, 2, ...).
			var prev float64
			hasPrev := false
			for _, c := range info.Chapters {
				v, err := strconv.ParseFloat(c.ID, 64)
				if err != nil {
					hasPrev = false
					continue
				}
				if hasPrev && v < prev {
					t.Fatalf("Chapter %q is out of order (previous was %q)", c.ID, strconv.FormatFloat(prev, 'f', -1, 64))
				}
				if hasPrev && v == prev {
					t.Fatalf("Duplicate chapter %q", c.ID)
				}
				prev, hasPrev = v, true
			}

			t.Logf("Fetched %d chapters for %s", len(info.Chapters), info.SeriesName)
		})
	}
}

// TestIntegration_FetchMangaInfo_SubManhwaChapter verifica que un capitulo suelto
// reporte nombres utilizables para las carpetas de descarga
// (<site>/<serie>/<capitulo>), no el titulo completo de la pagina.
func TestIntegration_FetchMangaInfo_SubManhwaChapter(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	url := "https://submanhwa.com/serie/mi-novia-ha-sido-entrenada-novela-2/53"
	info, err := module.FetchMangaInfo(url)
	if err != nil {
		t.Fatalf("Error fetching %s: %v", url, err)
	}
	if info == nil {
		t.Fatal("Got nil SiteInfo")
	}
	if info.Type != "single" {
		t.Fatalf("Expected single type, got %q", info.Type)
	}
	if len(info.Images) == 0 {
		t.Error("Expected at least one image")
	}
	if info.SeriesName != "Mi Novia ha sido Entrenada - NOVELA" {
		t.Errorf("SeriesName = %q", info.SeriesName)
	}
	if info.ChapterName != "Capítulo 53" {
		t.Errorf("ChapterName = %q", info.ChapterName)
	}
}

// TestIntegration_FetchMangaInfo_TMOHentai verifica que FetchMangaInfo liste
// todas las imagenes de un doujinshi desde la pagina lectora, tanto si se pasa
// la URL de la serie (/library/...) como la del lector (/view_uploads/...).
func TestIntegration_FetchMangaInfo_TMOHentai(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	testCases := []string{
		"https://tmohentai.app/library/doujinshi/19226/si-tan-solo-no-hubiera-cometido-ese-error-doraias-kazuyo-traduccion-de-terrordark",
		"https://tmohentai.app/view_uploads/18916",
	}

	for _, url := range testCases {
		t.Run(url, func(t *testing.T) {
			info, err := module.FetchMangaInfo(url)
			if err != nil {
				t.Fatalf("Error fetching %s: %v", url, err)
			}

			if info == nil {
				t.Fatal("Got nil SiteInfo")
			}
			if info.SiteID != "tmohentai" {
				t.Errorf("Expected SiteID 'tmohentai', got %q", info.SiteID)
			}
			if info.Type != "single" {
				t.Errorf("Expected single type, got %q", info.Type)
			}
			if info.SeriesName == "" {
				t.Error("Expected SeriesName to be set")
			}
			if len(info.Images) == 0 {
				t.Fatal("Expected at least one image")
			}

			first := info.Images[0]
			if !strings.HasPrefix(first.URL, "https://") {
				t.Errorf("Unexpected image URL %q", first.URL)
			}
			if first.Headers["Referer"] == "" {
				t.Error("Expected Referer header on image requests")
			}

			// Pages must stay in order: 1.webp, 2.webp, ...
			for i, img := range info.Images {
				if !strings.Contains(img.URL, fmt.Sprintf("/%d.", i+1)) {
					t.Fatalf("Image %d out of order: %q", i, img.URL)
				}
			}

			resp, err := http.Head(first.URL)
			if err != nil {
				t.Fatalf("HEAD %s failed: %v", first.URL, err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("Image URL returned status %d", resp.StatusCode)
			}

			t.Logf("Successfully fetched work: %s with %d images (%s)", info.SeriesName, len(info.Images), first.URL)
		})
	}
}

// TestIntegration_Timeout verifica que los timeouts funcionen correctamente
func TestIntegration_Timeout(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	module := newTestModuleDownloader(t)

	// URL que debería causar timeout (usando un dominio que no responde)
	// Nota: Este test puede ser flaky dependiendo de la configuración de red
	t.Run("InvalidDomain", func(t *testing.T) {
		start := time.Now()
		_, err := module.FetchMangaInfo("https://this-domain-should-not-exist-12345.com/page")
		duration := time.Since(start)

		// Debería fallar rápidamente (menos de 30 segundos)
		if duration > 30*time.Second {
			t.Errorf("Request took too long: %v", duration)
		}

		// Debería retornar un error
		if err == nil {
			t.Error("Expected error for invalid domain")
		}
	})
}

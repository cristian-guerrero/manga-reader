package downloader

import (
	"context"
	"fmt"
	"io"
	"log"
	"manga-visor/internal/archiver"
	"manga-visor/internal/database"
	"manga-visor/internal/persistence"
	"manga-visor/internal/services"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type Module struct {
	ctx        context.Context
	pm         *database.DownloaderRepository
	sm         *database.SettingsRepository
	logger     services.LoggerInterface
	algorithms []DownloaderInterface
	activeJobs sync.Map // map[string]*activeJob

	// Queue management
	queueLock        sync.Mutex
	queues           map[string][]*queuedJob // map[siteID]queue
	activeCounts     map[string]int          // map[siteID]count
	maxConcurrency   map[string]int          // map[siteID]limit for parallel chapters (0 = unlimited)
	maxParallelImages map[string]int          // map[siteID]limit for parallel images per chapter
}

type activeJob struct {
	cancel context.CancelFunc
}

type queuedJob struct {
	job  persistence.DownloadJob
	info *SiteInfo
}

func NewModule(pm *database.DownloaderRepository, sm *database.SettingsRepository, logger services.LoggerInterface) *Module {
	settings := sm.Get()
	algoConfig := settings.DownloadAlgorithmConfig
	if algoConfig == nil {
		algoConfig = persistence.DefaultSettings().DownloadAlgorithmConfig
	}

	maxConcurrency := make(map[string]int, len(algoConfig))
	maxParallelImages := make(map[string]int, len(algoConfig))
	for siteID, cfg := range algoConfig {
		if cfg.MaxParallelChapters > 0 {
			maxConcurrency[siteID] = cfg.MaxParallelChapters
		}
		if cfg.MaxParallelImages > 0 {
			maxParallelImages[siteID] = cfg.MaxParallelImages
		}
	}

	return &Module{
		pm:                pm,
		sm:                sm,
		logger:            logger,
		queues:            make(map[string][]*queuedJob),
		activeCounts:      make(map[string]int),
		maxConcurrency:    maxConcurrency,
		maxParallelImages: maxParallelImages,
		algorithms: []DownloaderInterface{
			&HitomiDownloader{},
			&ManhwaWebDownloader{},
			&ZonaTMODownloader{},
			&MangaDexDownloader{},
			&NHentaiDownloader{},
			&NHentaiWebsiteDownloader{},
			&NHentaiXXXDownloader{},
			&NHentaiComDownloader{},
			&HentaieraDownloader{},
			&IMHentaiDownloader{},
			&IMHentaiToDownloader{},
			&HentaivoxDownloader{},
			&Manga18Downloader{},
			&Comics18Downloader{},
			&HentaifcDownloader{},
			&ComicPornDownloader{},
			&EHentaiDownloader{},
			&SubManhwaDownloader{},
			&HentaiforceDownloader{},
			&Hentai2ReadDownloader{},
			&LHentaiDownloader{},
			&HentaiReadDownloader{},
			&MangaToonDownloader{},
			&ThreeHentaiDownloader{},
			&LectorHentaiDownloader{},
			&HentaiFoxDownloader{},
			&NHentaiToDownloader{},
			&MairimashitaIrumaDownloader{},
			&FalcoScanDownloader{},
			&TMOHentaiDownloader{},
		},
	}
}

func (m *Module) SetContext(ctx context.Context) {
	m.ctx = ctx
	m.StartClipboardMonitor()
}

func (m *Module) GetHistory() []persistence.DownloadJob {
	return m.pm.GetJobs()
}

func (m *Module) ClearHistory() {
	m.pm.ClearJobs()
}

func (m *Module) ClearDownloadsData() error {
	// 1. Clear jobs history
	m.pm.ClearJobs()
	m.notifyUpdate()

	// 2. Delete actual files
	settings := m.sm.Get()
	basePath := settings.DownloadPath
	if basePath == "" {
		homeDir, _ := os.UserHomeDir()
		basePath = filepath.Join(homeDir, ".manga-visor", "downloads")
	}

	// Safety check: ensure basePath is not empty or root
	if basePath == "" || basePath == "/" || basePath == "\\" {
		return services.NewValidationError(fmt.Sprintf("invalid download path: %s", basePath), nil)
	}

	// Remove all contents
	if err := os.RemoveAll(basePath); err != nil {
		return err
	}

	// Recreate directory
	return os.MkdirAll(basePath, 0755)
}

func (m *Module) RemoveJob(id string) {
	// Check if job is active and cancel it
	if activeJobData, ok := m.activeJobs.Load(id); ok {
		if aj, ok := activeJobData.(*activeJob); ok && aj.cancel != nil {
			aj.cancel() // Cancel the download context
			m.activeJobs.Delete(id)
			if m.logger != nil {
				m.logger.Infof("[Downloader] Cancelled active download: %s", id)
			}
		}
	}

	// Check if job is in queue and remove it
	m.queueLock.Lock()
	for siteID, queue := range m.queues {
		newQueue := []*queuedJob{}
		for _, qj := range queue {
			if qj.job.ID != id {
				newQueue = append(newQueue, qj)
			} else {
				if m.logger != nil {
					m.logger.Infof("[Downloader] Removed job from queue: %s (site: %s)", id, siteID)
				}
			}
		}
		m.queues[siteID] = newQueue
	}
	m.queueLock.Unlock()

	// Update job status to cancelled if it exists in persistence
	existingJobs := m.pm.GetJobs()
	for _, job := range existingJobs {
		if job.ID == id {
			if job.Status == persistence.StatusRunning || job.Status == persistence.StatusPending {
				m.pm.UpdateJob(id, map[string]interface{}{"status": persistence.StatusCancelled})
			}
			break
		}
	}

	// Remove from persistence
	m.pm.RemoveJob(id)
	m.notifyUpdate()
}

func (m *Module) FetchMangaInfo(url string) (*SiteInfo, error) {
	var algo DownloaderInterface
	for _, a := range m.algorithms {
		if a.CanHandle(url) {
			algo = a
			break
		}
	}

	if algo == nil {
		return nil, services.NewBusinessError("no algorithm found for this URL", nil)
	}

	return algo.GetImages(url)
}

func (m *Module) StartDownload(url string, overrideSeries string, overrideChapter string) (string, error) {
	var algo DownloaderInterface
	for _, a := range m.algorithms {
		if a.CanHandle(url) {
			algo = a
			break
		}
	}

	if algo == nil {
		return "", services.NewBusinessError("no algorithm found for this URL", nil)
	}

	// Normalize URL if supported by the algorithm
	normalizedURL := url
	if normalizer, ok := algo.(interface{ NormalizeURL(string) string }); ok {
		normalizedURL = normalizer.NormalizeURL(url)
	}

	// Check for existing jobs using normalized URL
	var existingJob *persistence.DownloadJob
	existingJobs := m.pm.GetJobs()
	for _, j := range existingJobs {
		if j.URL == normalizedURL || j.URL == url {
			temp := j
			existingJob = &temp
			break
		}
	}

	if existingJob != nil {
		if existingJob.Status == persistence.StatusCompleted {
			if m.logger != nil {
				m.logger.Infof("[Downloader] URL already completed: %s", url)
			}
			// Notify frontend that this download already exists
			m.notifyUpdate()
			return existingJob.ID, nil
		}

		if existingJob.Status == persistence.StatusRunning || existingJob.Status == persistence.StatusPending {
			// Check if it's actually running in memory
			_, isActive := m.activeJobs.Load(existingJob.ID)

			// Also check if it's in the pending queue
			m.queueLock.Lock()
			inQueue := false
			if queue, ok := m.queues[existingJob.Site]; ok {
				for _, qj := range queue {
					if qj.job.ID == existingJob.ID {
						inQueue = true
						break
					}
				}
			}
			m.queueLock.Unlock()

			if isActive || inQueue {
				if m.logger != nil {
					m.logger.Infof("[Downloader] URL actually active/queued: %s", url)
				}
				return existingJob.ID, nil
			}
			// If not active and not in queue, it's a zombie from previous run. Verify it.
			if m.logger != nil {
				m.logger.Infof("[Downloader] Found zombie job (Status: %s), resuming: %s", existingJob.Status, existingJob.ID)
			}
		}
	}

	info, err := algo.GetImages(url)
	if err != nil {
		return "", err
	}

	if info.Type == "series" {
		return "", services.NewBusinessError("this is a series URL, use FetchMangaInfo to select chapters", nil)
	}

	// Apply overrides if provided
	if overrideSeries != "" {
		info.SeriesName = overrideSeries
	}
	if overrideChapter != "" {
		info.ChapterName = overrideChapter
	}

	var jobID string
	var job persistence.DownloadJob

	if existingJob != nil {
		// Resume existing job
		jobID = existingJob.ID
		job = *existingJob
		// Update details in case they changed (e.g. total pages, though unlikely for same URL)
		job.Status = persistence.StatusPending
		job.SeriesName = info.SeriesName
		job.ChapterName = info.ChapterName
		job.TotalPages = len(info.Images)

		// Update persistence status to Pending so UI shows it waiting
		m.pm.UpdateJob(jobID, map[string]interface{}{
			"status": persistence.StatusPending,
		})
	} else {
		// Create new job
		jobID = fmt.Sprintf("%d", time.Now().UnixNano())
		job = persistence.DownloadJob{
			ID:          jobID,
			URL:         normalizedURL,
			Site:        algo.GetSiteID(),
			SeriesName:  info.SeriesName,
			ChapterName: info.ChapterName,
			Status:      persistence.StatusPending,
			Progress:    0,
			TotalPages:  len(info.Images),
			CreatedAt:   time.Now().Format(time.RFC3339),
		}
		m.pm.AddJob(job)
	}
	m.notifyUpdate() // Notify frontend

	// Check concurrency limits
	m.queueLock.Lock()
	defer m.queueLock.Unlock()

	siteID := algo.GetSiteID()
	limit, ok := m.maxConcurrency[siteID]
	if !ok {
		limit = 2 // Default concurrency limit for any site
	}
	active := m.activeCounts[siteID]

	// If limit is 0 (explicitly set to unlimited) or active count is below limit, start immediately
	if limit == 0 || active < limit {
		m.activeCounts[siteID]++
		go m.runDownload(job, info)
	} else {
		// Queue the job
		m.queues[siteID] = append(m.queues[siteID], &queuedJob{job: job, info: info})
		if m.logger != nil {
			m.logger.Infof("[Downloader] Queued job %s for site %s (Active: %d, Limit: %d)", jobID, siteID, active, limit)
		}
	}

	return jobID, nil
}

func (m *Module) runDownload(job persistence.DownloadJob, info *SiteInfo) {
	defer m.finalizeJob(job.Site)

	ctx, cancel := context.WithCancel(context.Background())
	m.activeJobs.Store(job.ID, &activeJob{cancel: cancel})
	defer m.activeJobs.Delete(job.ID)

	m.pm.UpdateJob(job.ID, map[string]interface{}{"status": persistence.StatusRunning})
	m.notifyUpdate()

	settings := m.sm.Get()
	basePath := settings.DownloadPath
	if basePath == "" {
		homeDir, _ := os.UserHomeDir()
		basePath = filepath.Join(homeDir, ".manga-visor", "downloads")
	}

	safeSeries := sanitizeFilename(stripLeadingBrackets(info.SeriesName))
	safeChapter := sanitizeFilename(stripLeadingBrackets(info.ChapterName))
	downloadDir := filepath.Join(basePath, info.SiteID, safeSeries, safeChapter)

	if err := os.MkdirAll(downloadDir, 0755); err != nil {
		m.failJob(job.ID, err.Error())
		return
	}

	m.pm.UpdateJob(job.ID, map[string]interface{}{"path": downloadDir})

	maxParallel := m.maxParallelImages[job.Site]
	if maxParallel < 1 {
		maxParallel = 1
	}

	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	var completedPages int32
	var hasFailed atomic.Bool
	var mdRefreshed atomic.Bool

	for i, img := range info.Images {
		select {
		case <-ctx.Done():
			wg.Wait()
			m.pm.UpdateJob(job.ID, map[string]interface{}{"status": persistence.StatusCancelled})
			m.notifyUpdate()
			return
		default:
		}

		if hasFailed.Load() {
			break
		}

		sem <- struct{}{}
		wg.Add(1)

		go func(idx int, imgData ImageDownload) {
			defer wg.Done()
			defer func() { <-sem }()

			if hasFailed.Load() {
				return
			}

			destFilename := sanitizeFilename(imgData.Filename)
			if destFilename == "" {
				destFilename = fmt.Sprintf("page_%04d", idx+1)
			}
			destPath := filepath.Join(downloadDir, destFilename)

			if fInfo, err := os.Stat(destPath); err == nil && fInfo.Size() > 0 {
				if m.logger != nil {
					m.logger.Debugf("[Downloader] Skipping existing file: %s", imgData.Filename)
				}
				atomic.AddInt32(&completedPages, 1)
				newProgress := int(atomic.LoadInt32(&completedPages))
				m.pm.UpdateJob(job.ID, map[string]interface{}{"progress": newProgress})
				m.notifyUpdate()
				return
			}

			if info.DownloadDelay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(info.DownloadDelay):
				}
			}

			err := downloadFileWithContext(ctx, imgData.URL, destPath, imgData.Headers, imgData.SkipHeaders)
			if err != nil {
				if err == context.Canceled || err == context.DeadlineExceeded {
					return
				}
				// For MangaDex, try refreshing the at-home server URLs once
				if job.Site == "mangadex.org" && info.Extra != nil && info.Extra["chapterId"] != "" {
					if !mdRefreshed.Load() {
						mdRefreshed.Store(true)
						m.refreshMangaDexUrls(info)
					}
					if mdRefreshed.Load() {
						freshImg := info.Images[idx]
						err = downloadFileWithContext(ctx, freshImg.URL, destPath, freshImg.Headers, freshImg.SkipHeaders)
					}
				}
				if err != nil {
					hasFailed.Store(true)
					cancel()
					m.failJob(job.ID, fmt.Sprintf("Failed to download page %d: %v", idx+1, err))
					return
				}
			}

			// Verify file was actually written with content
			if fInfo, statErr := os.Stat(destPath); statErr != nil || fInfo.Size() == 0 {
				hasFailed.Store(true)
				cancel()
				m.failJob(job.ID, fmt.Sprintf("Downloaded page %d is empty or missing (size: %d)", idx+1, fInfo.Size()))
				return
			}

			atomic.AddInt32(&completedPages, 1)
			newProgress := int(atomic.LoadInt32(&completedPages))
			m.pm.UpdateJob(job.ID, map[string]interface{}{"progress": newProgress})
			m.notifyUpdate()
		}(i, img)
	}

	wg.Wait()

	if hasFailed.Load() {
		return
	}

	select {
	case <-ctx.Done():
		m.pm.UpdateJob(job.ID, map[string]interface{}{"status": persistence.StatusCancelled})
		m.notifyUpdate()
		return
	default:
	}

	// After download, check if we need to extract any archives
	files, _ := os.ReadDir(downloadDir)
	for _, f := range files {
		if !f.IsDir() && archiver.IsArchive(f.Name()) {
			archivePath := filepath.Join(downloadDir, f.Name())
			if m.logger != nil {
				m.logger.Infof("[Downloader] Extracting archive: %s", f.Name())
			}
			if err := archiver.Extract(archivePath, downloadDir); err != nil {
				if m.logger != nil {
					m.logger.Errorf("[Downloader] Extraction failed: %v", err)
				}
			} else {
				os.Remove(archivePath)
			}
		}
	}

	now := time.Now().Format(time.RFC3339)
	m.pm.UpdateJob(job.ID, map[string]interface{}{
		"status":      persistence.StatusCompleted,
		"completedAt": now,
	})
	m.notifyUpdate()
}

func (m *Module) failJob(id string, err string) {
	m.pm.UpdateJob(id, map[string]interface{}{
		"status": persistence.StatusFailed,
		"error":  err,
	})
	m.notifyUpdate()
}

func (m *Module) finalizeJob(siteID string) {
	m.queueLock.Lock()
	defer m.queueLock.Unlock()

	m.activeCounts[siteID]--
	if m.activeCounts[siteID] < 0 {
		m.activeCounts[siteID] = 0 // Should not happen
	}

	// Check if there are pending jobs
	queue := m.queues[siteID]
	if len(queue) > 0 {
		// Pop first
		next := queue[0]
		m.queues[siteID] = queue[1:]

		// Start it
		m.activeCounts[siteID]++
		if m.logger != nil {
			m.logger.Infof("[Downloader] Starting queued job %s for site %s", next.job.ID, siteID)
		}
		go m.runDownload(next.job, next.info)
	}
}

func (m *Module) notifyUpdate() {
	if m.ctx != nil {
		runtime.EventsEmit(m.ctx, "download_updated")
	}
}

// VerifyDownloadComplete verifies if a completed download actually has all files
// Returns true only if the download is marked as completed AND has all files
func (m *Module) VerifyDownloadComplete(job persistence.DownloadJob) (bool, error) {
	if job.Status != persistence.StatusCompleted {
		return false, nil // No está marcada como completa
	}

	if job.Path == "" {
		return false, nil // No tiene path, no puede estar completa
	}

	// Verificar si la carpeta existe
	if _, err := os.Stat(job.Path); os.IsNotExist(err) {
		return false, nil // Carpeta no existe
	}

	// Contar archivos en la carpeta
	files, err := os.ReadDir(job.Path)
	if err != nil {
		return false, err
	}

	// Contar solo archivos de imagen
	imageCount := 0
	imageExts := map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true,
		".gif": true, ".webp": true, ".bmp": true,
	}

	for _, file := range files {
		if !file.IsDir() {
			ext := strings.ToLower(filepath.Ext(file.Name()))
			if imageExts[ext] {
				info, err := file.Info()
				if err == nil && info.Size() > 0 {
					imageCount++
				}
			}
		}
	}

	// Si faltan archivos, no está completa
	return imageCount >= job.TotalPages, nil
}

// ResumeIncompleteDownloads reanuda descargas incompletas si autoResume está activado
// NO reanuda descargas marcadas como "completed" (aunque falten archivos)
func (m *Module) ResumeIncompleteDownloads(autoResume bool) error {
	if !autoResume {
		return nil // Toggle está off
	}

	settings := m.sm.Get()
	if !settings.AutoResumeDownloads {
		return nil // Double check
	}

	jobs := m.pm.GetJobs()
	for _, job := range jobs {
		// NO reanudar descargas marcadas como "completed"
		// Aunque falten archivos, asumimos que el usuario las eliminó/movió intencionalmente
		if job.Status == persistence.StatusCompleted {
			continue
		}

		// Solo reanudar: failed, cancelled, o pending/running zombies
		if job.Status == persistence.StatusFailed ||
			job.Status == persistence.StatusCancelled ||
			(job.Status == persistence.StatusPending || job.Status == persistence.StatusRunning) {
			// Verificar si está realmente activa
			_, isActive := m.activeJobs.Load(job.ID)

			// También verificar si está en la cola
			m.queueLock.Lock()
			inQueue := false
			if queue, ok := m.queues[job.Site]; ok {
				for _, qj := range queue {
					if qj.job.ID == job.ID {
						inQueue = true
						break
					}
				}
			}
			m.queueLock.Unlock()

			if !isActive && !inQueue {
				// No está activa ni en cola, intentar reanudar
				if m.logger != nil {
					m.logger.Infof("[Downloader] Auto-resuming incomplete download: %s (status: %s)", job.ID, job.Status)
				}
				_, err := m.StartDownload(job.URL, job.SeriesName, job.ChapterName)
				if err != nil {
					if m.logger != nil {
						m.logger.Errorf("[Downloader] Failed to auto-resume job %s: %v", job.ID, err)
					}
				}
			}
		}
	}
	return nil
}

func sanitizeFilename(name string) string {
	if name == "" {
		return ""
	}

	// Replace invalid characters (including control chars)
	invalidPattern := regexp.MustCompile(`[\/\\:\*\?"<>\|\x00-\x1F]`)
	res := invalidPattern.ReplaceAllString(name, "_")

	// Normalize whitespace and NBSP
	res = strings.ReplaceAll(res, "\u00A0", " ")
	res = strings.Join(strings.Fields(res), " ") // collapse multiple spaces

	// Trim spaces and dots which are not allowed at the end in Windows
	res = strings.Trim(res, " .")

	// Avoid reserved device names on Windows
	lower := strings.ToLower(res)
	switch lower {
	case "con", "prn", "aux", "nul",
		"com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		res = "_" + res
	}

	// Ensure non-empty
	if res == "" {
		return ""
	}

	// Truncate segment length to keep paths safe (helps avoid Windows MAX_PATH)
	const maxRunes = 90
	if utf8.RuneCountInString(res) > maxRunes {
		// Truncate by runes, preserving extension if present
		ext := filepath.Ext(res)
		base := strings.TrimSuffix(res, ext)
		if utf8.RuneCountInString(base) > maxRunes {
			baseRunes := []rune(base)
			base = string(baseRunes[:maxRunes])
		}
		res = strings.TrimRight(base, " .") + ext
	}

	return res
}

// stripLeadingBrackets removes any leading text enclosed in square brackets [...]
// or parentheses (...) from the beginning of the name, including trailing whitespace.
// This cleans up titles like "[Group] Real Title", "(C96) [Group] Real Title",
// or "(C96) [Group (Author)] Real Title".
func stripLeadingBrackets(name string) string {
	if name == "" {
		return ""
	}
	re := regexp.MustCompile(`^(\[.*?\]|\(.*?\))\s*`)
	for {
		stripped := re.ReplaceAllString(name, "")
		if stripped == name {
			break
		}
		name = stripped
	}
	return strings.TrimSpace(name)
}

// downloadFileWithContext downloads a file with context support for cancellation and timeout
func downloadFileWithContext(ctx context.Context, url string, path string, headers map[string]string, skipHeaders bool) error {
	// Create HTTP client with timeout
	client := &http.Client{
		Timeout: 60 * time.Second, // Default timeout per request
	}
	var lastErr error

	// Retry configuration
	maxRetries := 3
	baseDelay := 2 * time.Second

	for attempt := 0; attempt <= maxRetries; attempt++ {
		// Check context cancellation before each attempt
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if attempt > 0 {
			// Exponential backoff: 2s, 4s, 8s
			sleepDuration := baseDelay * time.Duration(1<<uint(attempt-1))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(sleepDuration):
				// Delay completed, continue
			}
		}

		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return err // Fatal error building request
		}

		// Skip headers entirely if requested (required for some CDNs like MangaDex)
		if headers != nil {
			for k, v := range headers {
				req.Header.Set(k, v)
			}
		} else if !skipHeaders {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0")
		}

		resp, err := client.Do(req)
		if err != nil {
			// Check if it's a context error
			if err == context.Canceled || err == context.DeadlineExceeded {
				return err
			}
			lastErr = err
			log.Printf("[Downloader] Attempt %d failed for %s: %v", attempt+1, url, err)
			continue // Network error, retry
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			// Success - copy with context cancellation support
			out, err := os.Create(path)
			if err != nil {
				return err // File system error
			}
			defer out.Close()

			// Use io.Copy with context cancellation check
			done := make(chan error, 1)
			go func() {
				_, err := io.Copy(out, resp.Body)
				done <- err
			}()

			select {
			case <-ctx.Done():
				out.Close()
				os.Remove(path) // Clean up partial file
				return ctx.Err()
			case err := <-done:
				return err
			}
		}

		// Handle non-200 status codes
		lastErr = fmt.Errorf("bad status: %s", resp.Status)
		log.Printf("[Downloader] Attempt %d got status %d for %s", attempt+1, resp.StatusCode, url)

		// If it's a 503 or 429, we definitely want to retry.
		// For others (like 404), maybe not, but simple retry mechanism for now covers transient issues.
		if resp.StatusCode != http.StatusServiceUnavailable && resp.StatusCode != http.StatusTooManyRequests {
			// Optional: break here if we strictly don't want to retry 404s
		}
	}

	return services.NewNetworkError(fmt.Sprintf("failed after %d retries", maxRetries), lastErr)
}

// downloadFile is kept for backward compatibility but now uses background context
func downloadFile(url string, path string, headers map[string]string) error {
	return downloadFileWithContext(context.Background(), url, path, headers, false)
}

// GetAlgorithmConfig returns the current per-algorithm download concurrency config
func (m *Module) GetAlgorithmConfig() map[string]persistence.AlgorithmDownloadConfig {
	m.queueLock.Lock()
	defer m.queueLock.Unlock()

	config := make(map[string]persistence.AlgorithmDownloadConfig)
	for siteID := range m.maxConcurrency {
		chapters := m.maxConcurrency[siteID]
		images := m.maxParallelImages[siteID]
		if chapters < 1 {
			chapters = 1
		}
		if images < 1 {
			images = 1
		}
		config[siteID] = persistence.AlgorithmDownloadConfig{
			MaxParallelChapters: chapters,
			MaxParallelImages:   images,
		}
	}
	// Also include sites from maxParallelImages that might not be in maxConcurrency
	for siteID := range m.maxParallelImages {
		if _, ok := config[siteID]; !ok {
			chapters := m.maxConcurrency[siteID]
			images := m.maxParallelImages[siteID]
			if chapters < 1 {
				chapters = 1
			}
			if images < 1 {
				images = 1
			}
			config[siteID] = persistence.AlgorithmDownloadConfig{
				MaxParallelChapters: chapters,
				MaxParallelImages:   images,
			}
		}
	}
	return config
}

// SaveAlgorithmConfig persists the per-algorithm download concurrency config
// and applies it to the running module
func (m *Module) SaveAlgorithmConfig(config map[string]persistence.AlgorithmDownloadConfig) error {
	m.queueLock.Lock()
	defer m.queueLock.Unlock()

	for siteID, cfg := range config {
		if cfg.MaxParallelChapters > 0 {
			m.maxConcurrency[siteID] = cfg.MaxParallelChapters
		} else {
			delete(m.maxConcurrency, siteID)
		}
		if cfg.MaxParallelImages > 0 {
			m.maxParallelImages[siteID] = cfg.MaxParallelImages
		} else {
			delete(m.maxParallelImages, siteID)
		}
	}

	settings := m.sm.Get()
	settings.DownloadAlgorithmConfig = config
	return m.sm.Save(settings)
}

// refreshMangaDexUrls refreshes the at-home server URLs for a MangaDex download
func (m *Module) refreshMangaDexUrls(info *SiteInfo) bool {
	if info.Extra == nil || info.Extra["chapterId"] == "" {
		return false
	}

	chapterID := info.Extra["chapterId"]
	client := &http.Client{Timeout: 30 * time.Second}

	downloader := &MangaDexDownloader{}
	atHome, err := downloader.GetAtHomeServer(client, chapterID)
	if err != nil || atHome.Result != "ok" {
		if m.logger != nil {
			m.logger.Errorf("[Downloader] Failed to refresh MangaDex at-home server: %v", err)
		}
		return false
	}

	// Build a map of source filename to index
	sourceToIndex := make(map[string]int)
	for i, img := range info.Images {
		if img.SourceFilename != "" {
			sourceToIndex[img.SourceFilename] = i
		}
	}

	// Update all remaining image URLs using the fresh at-home data
	for _, filename := range atHome.Chapter.Data {
		if idx, ok := sourceToIndex[filename]; ok {
			imageURL := fmt.Sprintf("%s/data/%s/%s", atHome.BaseURL, atHome.Chapter.Hash, filename)
			info.Images[idx].URL = imageURL
			info.Images[idx].SkipHeaders = true
		}
	}

	if m.logger != nil {
		m.logger.Infof("[Downloader] Refreshed MangaDex at-home server URLs")
	}
	return true
}

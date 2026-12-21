package persistence

import (
	"fmt"
	"manga-visor/internal/version"
	"strings"
	"sync"
	"time"
)

const settingsFile = "settings.json"

// AlgorithmDownloadConfig represents per-algorithm download concurrency settings
type AlgorithmDownloadConfig struct {
	MaxParallelChapters int `json:"maxParallelChapters"`
	MaxParallelImages   int `json:"maxParallelImages"`
}

// GradientOrigin represents the origin point for radial gradient themes
type GradientOrigin struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Settings represents the application settings
type Settings struct {
	// Language code (en, es, etc.)
	Language string `json:"language"`
	// Theme ID
	Theme string `json:"theme"`
	// Default viewer mode (vertical, lateral)
	ViewerMode string `json:"viewerMode"`
	// Width percentage for vertical viewer (10-100)
	VerticalWidth int `json:"verticalWidth"`
	// Auto-scroll speed for vertical viewer (0-100)
	ScrollSpeed int `json:"scrollSpeed"`
	// Lateral viewer mode (single, double)
	LateralMode string `json:"lateralMode"`
	// Reading direction (ltr, rtl)
	ReadingDirection string `json:"readingDirection"`
	// Panic button key
	PanicKey string `json:"panicKey"`
	// Last opened folder path
	LastFolder string `json:"lastFolder"`
	// Sidebar collapsed state
	SidebarCollapsed bool `json:"sidebarCollapsed"`
	// Show image info overlay
	ShowImageInfo bool `json:"showImageInfo"`
	// Preload adjacent images
	PreloadImages bool `json:"preloadImages"`
	// Number of images to preload
	PreloadCount int `json:"preloadCount"`
	// Enable/Disable history tracking
	EnableHistory bool `json:"enableHistory"`
	// Minimum image size in KB to display
	MinImageSize int64 `json:"minImageSize"`
	// Process dropped folders (add to library and save history)
	ProcessDroppedFolders bool `json:"processDroppedFolders"`
	// Window dimensions
	WindowWidth     int  `json:"windowWidth"`
	WindowHeight    int  `json:"windowHeight"`
	WindowX         int  `json:"windowX"`
	WindowY         int  `json:"windowY"`
	WindowMaximized bool `json:"windowMaximized"`
	// Last page visited (for startup restore)
	LastPage string `json:"lastPage"`
	// Enabled menu items
	EnabledMenuItems map[string]bool `json:"enabledMenuItems"`
	// Download path
	DownloadPath string `json:"downloadPath"`
	// Clipboard auto monitor
	ClipboardAutoMonitor bool `json:"clipboardAutoMonitor"`
	// Auto resume incomplete downloads
	AutoResumeDownloads bool `json:"autoResumeDownloads"`
	// Tab memory saving mode (unmount inactive tabs)
	TabMemorySaving bool `json:"tabMemorySaving"`
	// Restore tabs on startup
	RestoreTabs bool `json:"restoreTabs"`
	// Saved tabs state (JSON string)
	SavedTabs string `json:"savedTabs"`
	// Generate thumbnails for images
	GenerateThumbnails bool `json:"generateThumbnails"`
	// Per-theme accent colors { themeId: color }
	ThemeAccents map[string]string `json:"themeAccents"`
	// Per-theme gradient origin { themeId: {x, y} }
	GradientOrigins map[string]GradientOrigin `json:"gradientOrigins"`
	// Per-algorithm download concurrency config
	DownloadAlgorithmConfig map[string]AlgorithmDownloadConfig `json:"downloadAlgorithmConfig"`

	// Auto-update settings
	AutoUpdate    bool   `json:"autoUpdate"`
	UpdateChannel string `json:"updateChannel"`

	// Local network server
	LocalNetworkServer bool `json:"localNetworkServer"`

	// Active library ID (for restoring on startup)
	ActiveLibraryID string `json:"activeLibraryId"`
}

// DefaultSettings returns the default settings
func DefaultSettings() *Settings {
	return &Settings{
		Language:         "en",
		Theme:            "dark",
		ViewerMode:       "vertical",
		VerticalWidth:    80,
		ScrollSpeed:      50,
		LateralMode:      "single",
		ReadingDirection: "ltr",
		PanicKey:         "Escape",
		LastFolder:       "",
		SidebarCollapsed: false,
		ShowImageInfo:    false,
		PreloadImages:    true,
		PreloadCount:     3,

		EnableHistory:         true,
		MinImageSize:          0,
		ProcessDroppedFolders: true,
		WindowWidth:           1280,
		WindowHeight:          800,
		WindowX:               -1, // -1 means center
		WindowY:               -1,
		WindowMaximized:       false,
		LastPage:              "home",
		EnabledMenuItems: map[string]bool{
			"home":            true,
			"history":         true,
			"oneShot":         true,
			"series":          true,
			"explorer":        true,
			"download":        true,
			"colorizer":       true,
			"settings":        true,
			"library-manager": true,
		},
		DownloadPath:         "", // empty means default
		ClipboardAutoMonitor: true,
		AutoResumeDownloads:  false,
		TabMemorySaving:      true,
		RestoreTabs:          false,
		SavedTabs:            "",
		GenerateThumbnails:   true,
		ThemeAccents:         map[string]string{},
		GradientOrigins:      map[string]GradientOrigin{},
		DownloadAlgorithmConfig: map[string]AlgorithmDownloadConfig{
			"hitomi.la":        {MaxParallelChapters: 2, MaxParallelImages: 1},
			"zonatmo":          {MaxParallelChapters: 3, MaxParallelImages: 1},
			"mangadex.org":     {MaxParallelChapters: 3, MaxParallelImages: 1},
			"nhentai.net":      {MaxParallelChapters: 2, MaxParallelImages: 1},
			"nhentai.xxx":      {MaxParallelChapters: 2, MaxParallelImages: 1},
			"nhentai.com":      {MaxParallelChapters: 2, MaxParallelImages: 1},
			"e-hentai.org":     {MaxParallelChapters: 3, MaxParallelImages: 1},
			"mangatoon.mobi":   {MaxParallelChapters: 3, MaxParallelImages: 1},
			"imhentai.xxx":     {MaxParallelChapters: 2, MaxParallelImages: 1},
			"imhentai.to":      {MaxParallelChapters: 2, MaxParallelImages: 1},
			"manga18.club":     {MaxParallelChapters: 4, MaxParallelImages: 1},
			"submanhwa.com":    {MaxParallelChapters: 3, MaxParallelImages: 1},
			"hentaiforce.net":  {MaxParallelChapters: 2, MaxParallelImages: 1},
			"hentaivox.com":    {MaxParallelChapters: 2, MaxParallelImages: 1},
			"hentai2read.com":  {MaxParallelChapters: 4, MaxParallelImages: 1},
			"lhentai.com":      {MaxParallelChapters: 2, MaxParallelImages: 1},
			"nhentai.website":  {MaxParallelChapters: 2, MaxParallelImages: 1},
			"hentairead.io":    {MaxParallelChapters: 2, MaxParallelImages: 1},
			"3hentai.net":      {MaxParallelChapters: 1, MaxParallelImages: 1},
			"lectorhentai.com": {MaxParallelChapters: 3, MaxParallelImages: 1},
			"hentaifox.com":    {MaxParallelChapters: 2, MaxParallelImages: 1},
			"nhentai.to":       {MaxParallelChapters: 2, MaxParallelImages: 1},
			"tmohentai":        {MaxParallelChapters: 3, MaxParallelImages: 1},
		},
		AutoUpdate:         true,
		UpdateChannel:      defaultUpdateChannel(),
		LocalNetworkServer: false,
	}
}

// SettingsManager handles settings persistence
type SettingsManager struct {
	settings *Settings
	mu       sync.RWMutex
	// Debounce timer for saving to disk
	saveTimer *time.Timer
	// Mutex for the timer itself
	tmMu sync.Mutex
}

// NewSettingsManager creates a new settings manager
func NewSettingsManager() *SettingsManager {
	sm := &SettingsManager{
		settings: DefaultSettings(),
	}
	sm.Load()
	return sm
}

// Get returns the current settings
func (sm *SettingsManager) Get() *Settings {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	// Return a copy to prevent external modification
	copy := *sm.settings
	return &copy
}

// Save saves the settings to disk
func (sm *SettingsManager) Save(settings *Settings) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	sm.settings = settings
	return saveJSON(settingsFile, settings)
}

// Load loads the settings from disk
func (sm *SettingsManager) Load() error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if !fileExists(settingsFile) {
		// Save default settings
		return saveJSON(settingsFile, sm.settings)
	}

	settings := DefaultSettings()

	if err := loadJSON(settingsFile, settings); err != nil {
		return err
	}

	sm.settings = settings
	return nil
}

// Flush immediately saves any pending changes to disk
func (sm *SettingsManager) Flush() error {
	sm.tmMu.Lock()
	if sm.saveTimer != nil {
		sm.saveTimer.Stop()
		sm.saveTimer = nil
	}
	sm.tmMu.Unlock()

	sm.mu.Lock()
	settings := *sm.settings
	sm.mu.Unlock()

	return saveJSON(settingsFile, &settings)
}

// scheduleSave schedules a save operation after a debounce period
func (sm *SettingsManager) scheduleSave() {
	sm.tmMu.Lock()
	defer sm.tmMu.Unlock()

	if sm.saveTimer != nil {
		sm.saveTimer.Stop()
	}

	sm.saveTimer = time.AfterFunc(1*time.Second, func() {
		sm.mu.Lock()
		settings := *sm.settings
		sm.mu.Unlock()

		err := saveJSON(settingsFile, &settings)
		if err != nil {
			fmt.Printf("[SettingsManager] Failed to save settings: %v\n", err)
		} else {
			fmt.Printf("[SettingsManager] Settings saved to disk (debounced)\n")
		}
	})
}

// Update updates specific settings fields
func (sm *SettingsManager) Update(updates map[string]interface{}) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	// Apply updates
	for key, value := range updates {
		if key == "savedTabs" {
			// Don't log full content for savedTabs as it's too large
			fmt.Printf("[SettingsManager] Updating field %s (content hidden)\n", key)
		} else {
			fmt.Printf("[SettingsManager] Updating field %s to %v\n", key, value)
		}
		switch key {
		case "language":
			if v, ok := value.(string); ok {
				sm.settings.Language = v
			}
		case "theme":
			if v, ok := value.(string); ok {
				sm.settings.Theme = v
			}
		case "viewerMode":
			if v, ok := value.(string); ok {
				sm.settings.ViewerMode = v
			}
		case "verticalWidth":
			if v, ok := value.(float64); ok {
				sm.settings.VerticalWidth = int(v)
			}
		case "scrollSpeed":
			if v, ok := value.(float64); ok {
				sm.settings.ScrollSpeed = int(v)
			}
		case "lateralMode":
			if v, ok := value.(string); ok {
				sm.settings.LateralMode = v
			}
		case "readingDirection":
			if v, ok := value.(string); ok {
				sm.settings.ReadingDirection = v
			}
		case "panicKey":
			if v, ok := value.(string); ok {
				sm.settings.PanicKey = v
			}
		case "lastFolder":
			if v, ok := value.(string); ok {
				sm.settings.LastFolder = v
			}
		case "sidebarCollapsed":
			if v, ok := value.(bool); ok {
				sm.settings.SidebarCollapsed = v
			}
		case "showImageInfo":
			if v, ok := value.(bool); ok {
				sm.settings.ShowImageInfo = v
			}
		case "preloadImages":
			if v, ok := value.(bool); ok {
				sm.settings.PreloadImages = v
			}
		case "preloadCount":
			if v, ok := value.(float64); ok {
				sm.settings.PreloadCount = int(v)
			}
		case "enableHistory":
			if v, ok := value.(bool); ok {
				sm.settings.EnableHistory = v
			}
		case "minImageSize":
			// fmt.Printf("Updating minImageSize: %v (%T)\n", value, value)
			if v, ok := value.(float64); ok {
				sm.settings.MinImageSize = int64(v)
			} else if v, ok := value.(int); ok {
				sm.settings.MinImageSize = int64(v)
			} else if v, ok := value.(int64); ok {
				sm.settings.MinImageSize = v
			} else {
				fmt.Printf("Failed to update minImageSize: invalid type %v (%T)\n", value, value)
			}
		case "processDroppedFolders":
			if v, ok := value.(bool); ok {
				sm.settings.ProcessDroppedFolders = v
			}
		case "windowWidth":
			if v, ok := value.(float64); ok {
				sm.settings.WindowWidth = int(v)
			} else if v, ok := value.(int); ok {
				sm.settings.WindowWidth = v
			}
		case "windowHeight":
			if v, ok := value.(float64); ok {
				sm.settings.WindowHeight = int(v)
			} else if v, ok := value.(int); ok {
				sm.settings.WindowHeight = v
			}
		case "windowX":
			if v, ok := value.(float64); ok {
				sm.settings.WindowX = int(v)
			} else if v, ok := value.(int); ok {
				sm.settings.WindowX = v
			}
		case "windowY":
			if v, ok := value.(float64); ok {
				sm.settings.WindowY = int(v)
			} else if v, ok := value.(int); ok {
				sm.settings.WindowY = v
			}
		case "windowMaximized":
			if v, ok := value.(bool); ok {
				sm.settings.WindowMaximized = v
			}
		case "lastPage":
			if v, ok := value.(string); ok {
				sm.settings.LastPage = v
			}
		case "enabledMenuItems":
			if v, ok := value.(map[string]interface{}); ok {
				newMap := make(map[string]bool)
				for k, val := range v {
					if boolVal, ok := val.(bool); ok {
						newMap[k] = boolVal
					}
				}
				sm.settings.EnabledMenuItems = newMap
			}
		case "downloadPath":
			if v, ok := value.(string); ok {
				sm.settings.DownloadPath = v
			}
		case "clipboardAutoMonitor":
			if v, ok := value.(bool); ok {
				sm.settings.ClipboardAutoMonitor = v
			}
		case "autoResumeDownloads":
			if v, ok := value.(bool); ok {
				sm.settings.AutoResumeDownloads = v
			}
		case "tabMemorySaving":
			if v, ok := value.(bool); ok {
				sm.settings.TabMemorySaving = v
			}
		case "restoreTabs":
			if v, ok := value.(bool); ok {
				sm.settings.RestoreTabs = v
			}
		case "savedTabs":
			if v, ok := value.(string); ok {
				sm.settings.SavedTabs = v
			}
		case "generateThumbnails":
			if v, ok := value.(bool); ok {
				sm.settings.GenerateThumbnails = v
			}
		case "autoUpdate":
			if v, ok := value.(bool); ok {
				sm.settings.AutoUpdate = v
			}
		case "updateChannel":
			if v, ok := value.(string); ok {
				sm.settings.UpdateChannel = v
			}
		case "themeAccents":
			if v, ok := value.(map[string]interface{}); ok {
				newMap := make(map[string]string)
				for k, val := range v {
					if strVal, ok := val.(string); ok {
						newMap[k] = strVal
					}
				}
				sm.settings.ThemeAccents = newMap
			}
		case "gradientOrigins":
			if v, ok := value.(map[string]interface{}); ok {
				newMap := make(map[string]GradientOrigin)
				for k, val := range v {
					if originMap, ok := val.(map[string]interface{}); ok {
						origin := GradientOrigin{}
						if x, ok := originMap["x"].(float64); ok {
							origin.X = int(x)
						}
						if y, ok := originMap["y"].(float64); ok {
							origin.Y = int(y)
						}
						newMap[k] = origin
					}
				}
				sm.settings.GradientOrigins = newMap
			}
		}

	}

	// Schedule a debounced save instead of saving immediately
	sm.scheduleSave()
	return nil
}

func defaultUpdateChannel() string {
	v := version.Version
	if strings.HasPrefix(v, "v") && len(v) > 1 && v[1] >= '0' && v[1] <= '9' {
		return "stable"
	}
	return "dev"
}

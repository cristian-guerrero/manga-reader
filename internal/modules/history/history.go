package history

import (
	"context"
	"manga-visor/internal/database"
	"manga-visor/internal/persistence"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Module handles History logic
type Module struct {
	ctx      context.Context
	history  *database.HistoryRepository
	settings *database.SettingsRepository
}

// NewModule creates a new History module
func NewModule(history *database.HistoryRepository, settings *database.SettingsRepository) *Module {
	return &Module{
		history:  history,
		settings: settings,
	}
}

// SetContext sets the Wails context
func (m *Module) SetContext(ctx context.Context) {
	m.ctx = ctx
}

// GetHistory returns all history entries
func (m *Module) GetHistory() []persistence.HistoryEntry {
	return m.history.GetAll()
}

// GetHistoryEntry returns a specific history entry
func (m *Module) GetHistoryEntry(folderPath string) *persistence.HistoryEntry {
	return m.history.Get(folderPath)
}

// AddHistory adds or updates a history entry
func (m *Module) AddHistory(entry persistence.HistoryEntry) error {
	if !m.canRecord() {
		return nil
	}

	if err := m.history.Add(entry); err != nil {
		return err
	}
	m.emitHistoryUpdated()
	return nil
}

// TouchHistory registers a folder visit without changing the reading progress.
// It is used when a folder is entered from the explorer so Home/History update
// as soon as the folder is opened, matching the Recently Viewed behavior.
func (m *Module) TouchHistory(folderPath string, folderName string, totalImages int) error {
	if folderPath == "" {
		return nil
	}
	if !m.canRecord() {
		return nil
	}

	if err := m.history.Touch(folderPath, folderName, totalImages); err != nil {
		return err
	}
	m.emitHistoryUpdated()
	return nil
}

// canRecord reports whether history should be written right now: it must be
// enabled in settings and not be in "Anonymous Mode" (all menus disabled).
func (m *Module) canRecord() bool {
	settings := m.settings.Get()
	if !settings.EnableHistory {
		return false
	}

	if len(settings.EnabledMenuItems) > 0 {
		for _, enabled := range settings.EnabledMenuItems {
			if enabled {
				return true
			}
		}
		return false
	}

	return true
}

// RemoveHistory removes a history entry
func (m *Module) RemoveHistory(folderPath string) error {
	err := m.history.Remove(folderPath)
	if err == nil {
		m.emitHistoryUpdated()
	}
	return err
}

// ClearHistory clears all history
func (m *Module) ClearHistory() error {
	err := m.history.Clear()
	if err == nil {
		m.emitHistoryUpdated()
	}
	return err
}

// emitHistoryUpdated tells the frontend to reload the history lists (Home and
// History tab). It is a no-op while the Wails context is unavailable, e.g. in
// tests or before the startup hook ran.
func (m *Module) emitHistoryUpdated() {
	if m.ctx == nil {
		return
	}
	runtime.EventsEmit(m.ctx, "history_updated")
}

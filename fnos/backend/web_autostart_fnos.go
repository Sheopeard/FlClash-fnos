package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metacubex/mihomo/log"
)

type nativeProfilesMetaFnOS struct {
	CurrentProfileID string                   `json:"currentProfileId"`
	AutoStart        *bool                    `json:"autoStart"`
	Profiles         []nativeProfileItemFnOS  `json:"profiles"`
}

type nativeProfileItemFnOS struct {
	ID          string            `json:"id"`
	SelectedMap map[string]string `json:"selectedMap"`
}

// loadSavedSelectedMapFnOS reads native_profiles.json from dataDir and returns
// the selectedMap for currentProfileId and whether listener auto-start is allowed.
func loadSavedSelectedMapFnOS(dataDir string) (selectedMap map[string]string, allowListener bool) {
	allowListener = true
	raw, err := os.ReadFile(filepath.Join(dataDir, "native_profiles.json"))
	if err != nil || len(raw) == 0 {
		return nil, true
	}
	var meta nativeProfilesMetaFnOS
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, true
	}
	if meta.AutoStart != nil && !*meta.AutoStart {
		allowListener = false
	}
	if meta.CurrentProfileID == "" {
		return nil, allowListener
	}
	for _, p := range meta.Profiles {
		if p.ID == meta.CurrentProfileID && len(p.SelectedMap) > 0 {
			return p.SelectedMap, allowListener
		}
	}
	return nil, allowListener
}

func autoStartSavedConfigFnOS() {
	dataDir := webDataDir
	if dataDir == "" {
		return
	}
	if !isInit.Load() {
		if err := handleInit(&InitParams{HomeDir: dataDir, Version: 0}); err != nil {
			log.Warnln("[FlClash-web] auto-init failed: %v", err)
			return
		}
	}
	if strings.TrimSpace(os.Getenv("FLCLASH_DISABLE_AUTOSTART")) == "1" {
		return
	}
	cfgPath := filepath.Join(dataDir, "config.yaml")
	info, err := os.Stat(cfgPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return
	}

	selectedMap, allowListener := loadSavedSelectedMapFnOS(dataDir)
	if !allowListener {
		return
	}

	if err := handleSetupConfig(&SetupParams{
		SelectedMap: selectedMap,
		Options: CoreOptions{
			TestURL:          "https://www.gstatic.com/generate_204",
			DelayTestTimeout: 5000,
		},
	}); err != nil {
		log.Warnln("[FlClash-web] auto-setup config failed: %v", err)
		return
	}

	handleStartListener()
	if webStartTimeMs.Load() == 0 {
		webStartTimeMs.Store(time.Now().UnixMilli())
	}
	log.Infoln("[FlClash-web] Auto-started saved config from %s", cfgPath)
}

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	legacyAutoName = "MyToDo_AutoBackup.json"
	autoKeep       = 3
	safetyKeep     = 3
)

var (
	reAutoBackup = regexp.MustCompile(`^MyToDo_AutoBackup_(\d{4}-\d{2}-\d{2})\.json$`)
	reSafetyCopy = regexp.MustCompile(`^MyToDo_Before(Reset|Restore)_(\d{4}-\d{2}-\d{2})_(\d{2}-\d{2}-\d{2})\.json$`)
	reKeptBackup = regexp.MustCompile(`^MyToDo_Kept_(\d{4}-\d{2}-\d{2})_(\d{2}-\d{2}-\d{2})(?:_\d+)?\.json$`)
)

type AppConfig struct {
	StartMinimized    bool   `json:"start_minimized"`
	AutoBackupEnabled bool   `json:"auto_backup_enabled"`
	AutoBackupFolder  string `json:"auto_backup_folder"`
}

type SaveFileCandidate struct {
	ID       string
	Kind     string
	Path     string
	MTime    time.Time
	Day      string
	Tasks    int
	Subjects int
}

type SaveFileSummary struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	File     string `json:"file"`
	Folder   string `json:"folder"`
	Day      string `json:"day"`
	Time     string `json:"time"`
	Modified string `json:"modified"`
	Tasks    int    `json:"tasks"`
	Subjects int    `json:"subjects"`
}

type App struct {
	ctx        context.Context
	mu         sync.Mutex
	fileMu     sync.Mutex
	tray       *SystemTray
	forceQuit  bool
	todayCount int
	isOverdue  bool
	overdueCount int
}

func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	cfg := loadAppConfig()
	if cfg.StartMinimized {
		a.mu.Lock()
		if a.tray == nil {
			a.tray = StartSystemTray(a, a.todayCount, a.isOverdue)
		}
		a.mu.Unlock()
	}
	go func() {
		for i := 0; i < 30; i++ {
			if enableSmoothWindowAnimations() {
				break
			}
			time.Sleep(80 * time.Millisecond)
		}
	}()
}

func (a *App) beforeClose(ctx context.Context) bool {
	cfg := loadAppConfig()
	a.mu.Lock()
	shouldHide := !a.forceQuit && cfg.StartMinimized && a.tray != nil && a.tray.running()
	a.mu.Unlock()
	if shouldHide {
		runtime.WindowHide(ctx)
		return true
	}
	a.mu.Lock()
	a.forceQuit = true
	t := a.tray
	a.tray = nil
	a.mu.Unlock()
	if t != nil {
		t.Stop()
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	t := a.tray
	a.tray = nil
	a.mu.Unlock()
	if t != nil {
		t.Stop()
	}
}

func (a *App) onSecondInstanceLaunch(data options.SecondInstanceData) {
	a.ShowWindow()
}

func (a *App) ShowWindow() {
	if a.ctx != nil {
		// Restore only a minimised window (restoring a maximised one would un-maximise it).
		if found, minimised := ownWindowMinimised(); !found || minimised {
			runtime.WindowUnminimise(a.ctx)
		}
		runtime.WindowShow(a.ctx)
	}
	bringOwnWindowToFrontWin32()
}


func (a *App) TriggerTrayAction(action string) {
	switch action {
	case "today", "overdue", "calendar":
		a.ShowWindow()
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "tray:action", action)
		}
	case "backup":
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "tray:action", "backup")
		}
	}
}

func (a *App) ExitApp() {
	a.mu.Lock()
	a.forceQuit = true
	t := a.tray
	a.tray = nil
	a.mu.Unlock()
	if t != nil {
		t.Stop()
	}
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		os.Exit(0)
	}()
}

// =====================================================================
// FRAMELESS WINDOW CONTROLS
// =====================================================================
func (a *App) WindowMinimize() {
	if animateMinimizeWindow() {
		return
	}
	if a.ctx != nil {
		runtime.WindowMinimise(a.ctx)
	}
}

func (a *App) WindowToggleMaximize() bool {
	if isMax, ok := animateToggleMaximizeWindow(); ok {
		return isMax
	}
	if a.ctx != nil {
		runtime.WindowToggleMaximise(a.ctx)
		return runtime.WindowIsMaximised(a.ctx)
	}
	return false
}

func (a *App) WindowClose() {
	cfg := loadAppConfig()
	a.mu.Lock()
	hideToTray := cfg.StartMinimized && a.tray != nil && a.tray.running()
	a.mu.Unlock()
	if hideToTray && a.ctx != nil {
		runtime.WindowHide(a.ctx)
		return
	}
	a.ExitApp()
}

// =====================================================================
// STORAGE PATHS & CONFIG HELPERS
// =====================================================================
const (
	dataDirName    = "ToDoDashboard_Data"
	oldDataDirName = "My To Do Dashboard 2.2" // used up to version 2.4
)

var migrateDataDirOnce sync.Once

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

func getDataDir() string {
	dir := filepath.Join(homeDir(), dataDirName)
	old := filepath.Join(homeDir(), oldDataDirName)
	// Renames the old folder once, so settings and backups move with it.
	migrateDataDirOnce.Do(func() {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			_ = os.Rename(old, dir)
		}
	})
	// If the rename failed (a file in the old folder was open), keep using the
	// old folder this time and try again at the next start.
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if st, oerr := os.Stat(old); oerr == nil && st.IsDir() {
			return old
		}
	}
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func getConfigPath() string    { return filepath.Join(getDataDir(), "app_config.json") }
func getStatePath() string     { return filepath.Join(getDataDir(), "app_state.json") }
func getStateBakPath() string  { return filepath.Join(getDataDir(), "app_state.bak.json") }

func loadAppConfig() AppConfig {
	cfg := AppConfig{
		StartMinimized:    false,
		AutoBackupEnabled: true,
		AutoBackupFolder:  getDataDir(),
	}
	raw, err := os.ReadFile(getConfigPath())
	if err != nil {
		return cfg
	}
	var m map[string]interface{}
	if json.Unmarshal(raw, &m) == nil {
		if v, ok := m["start_minimized"].(bool); ok {
			cfg.StartMinimized = v
		}
		if v, ok := m["auto_backup_enabled"].(bool); ok {
			cfg.AutoBackupEnabled = v
		}
		if v, ok := m["auto_backup_folder"].(string); ok && strings.TrimSpace(v) != "" {
			cfg.AutoBackupFolder = v
			// The saved default folder still has the old name: follow the rename.
			oldDir := filepath.Join(homeDir(), oldDataDirName)
			if strings.EqualFold(filepath.Clean(v), oldDir) {
				cfg.AutoBackupFolder = getDataDir()
			}
		}
	}
	return cfg
}

func saveAppConfig(cfg AppConfig) {
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = atomicWriteFile(getConfigPath(), data)
	}
}

func getBackupFolder() string {
	f := strings.TrimSpace(loadAppConfig().AutoBackupFolder)
	if f == "" {
		return getDataDir()
	}
	return f
}

func customBackupFolderMissing() string {
	f := strings.TrimSpace(loadAppConfig().AutoBackupFolder)
	if f == "" {
		return ""
	}
	absF, _ := filepath.Abs(f)
	absDef, _ := filepath.Abs(getDataDir())
	if strings.EqualFold(absF, absDef) {
		return ""
	}
	st, err := os.Stat(f)
	if err != nil || !st.IsDir() {
		return f
	}
	return ""
}

var (
	atomicWriteMu sync.Mutex // one atomic write at a time (they share the same .tmp file name)
	cfgMu         sync.Mutex // config load-modify-save
)

func atomicWriteFile(path string, data []byte) error {
	atomicWriteMu.Lock()
	defer atomicWriteMu.Unlock()
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = f.Sync()
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	var rerr error
	for i := 0; i < 6; i++ {
		if rerr = os.Rename(tmp, path); rerr == nil {
			return nil
		}
		time.Sleep(40 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return rerr
}

func payloadIsEmpty(d map[string]interface{}) bool {
	if d == nil {
		return true
	}
	tArr, _ := d["tasks"].([]interface{})
	sArr, _ := d["subjects"].([]interface{})
	return len(tArr) == 0 && len(sArr) == 0
}

func payloadCounts(d map[string]interface{}) (int, int) {
	if d == nil {
		return 0, 0
	}
	tArr, _ := d["tasks"].([]interface{})
	sArr, _ := d["subjects"].([]interface{})
	totalTasks := len(tArr)
	for _, s := range sArr {
		if sm, ok := s.(map[string]interface{}); ok {
			if st, ok := sm["tasks"].([]interface{}); ok {
				totalTasks += len(st)
			}
		}
	}
	return totalTasks, len(sArr)
}

func stateCounts(d map[string]interface{}) (int, int) {
	var tArr, sArr []interface{}
	if ts, ok := d["MyToDo_V4_Tasks"].(string); ok && ts != "" {
		_ = json.Unmarshal([]byte(ts), &tArr)
	}
	if ss, ok := d["studySubsV50"].(string); ok && ss != "" {
		_ = json.Unmarshal([]byte(ss), &sArr)
	}
	return payloadCounts(map[string]interface{}{"tasks": tArr, "subjects": sArr})
}

func stateFileToPayload(path string) map[string]interface{} {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var d map[string]interface{}
	if json.Unmarshal(raw, &d) != nil || d == nil {
		return nil
	}
	parseArr := func(key string) []interface{} {
		var out []interface{}
		if s, ok := d[key].(string); ok && s != "" {
			_ = json.Unmarshal([]byte(s), &out)
		}
		if out == nil {
			out = []interface{}{}
		}
		return out
	}
	parseObj := func(key string) map[string]interface{} {
		out := map[string]interface{}{}
		if s, ok := d[key].(string); ok && s != "" {
			_ = json.Unmarshal([]byte(s), &out)
		}
		return out
	}
	var subs []interface{}
	for _, k := range []string{"studySubsV50", "studySubsV45", "studySubsV44"} {
		if s, ok := d[k].(string); ok && s != "" {
			if json.Unmarshal([]byte(s), &subs) == nil && subs != nil {
				break
			}
		}
	}
	if subs == nil {
		subs = []interface{}{}
	}
	payload := map[string]interface{}{
		"tasks":         parseArr("MyToDo_V4_Tasks"),
		"subjects":      subs,
		"shortcuts":     parseArr("MyToDo_V4_Shortcuts"),
		"notifSettings": parseObj("MyToDo_V4_NotifSettings"),
		"trashBin":      parseArr("MyToDo_TrashBin"),
	}
	if payloadIsEmpty(payload) {
		return nil
	}
	return payload
}

func rotateAutoBackups(folder string) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	var dated []string
	for _, e := range entries {
		if !e.IsDir() && reAutoBackup.MatchString(e.Name()) {
			dated = append(dated, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dated)))
	for i := autoKeep; i < len(dated); i++ {
		_ = os.Remove(filepath.Join(folder, dated[i]))
	}
}

func migrateLegacyBackup(folder string) {
	oldPath := filepath.Join(folder, legacyAutoName)
	st, err := os.Stat(oldPath)
	if err != nil || st.IsDir() {
		return
	}
	day := st.ModTime().Format("2006-01-02")
	newPath := filepath.Join(folder, "MyToDo_AutoBackup_"+day+".json")
	if _, err := os.Stat(newPath); os.IsNotExist(err) {
		_ = os.Rename(oldPath, newPath)
	}
}

// =====================================================================
// BACKUP, RESTORE & SAVE FILES API (100% PARITY WITH PYTHON BACKEND)
// =====================================================================
func (a *App) BackupData(jsonData string) string {
	home, _ := os.UserHomeDir()
	defaultDir := filepath.Join(home, "Documents")
	defaultName := "MyToDo_Backup.json"
	for c := 1; ; c++ {
		if _, err := os.Stat(filepath.Join(defaultDir, defaultName)); os.IsNotExist(err) {
			break
		}
		defaultName = fmt.Sprintf("MyToDo_Backup (%d).json", c)
	}

	outPath, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:            "Save Backup",
		DefaultDirectory: defaultDir,
		DefaultFilename:  defaultName,
		Filters: []runtime.FileFilter{
			{DisplayName: "JSON Files (*.json)", Pattern: "*.json"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || outPath == "" {
		return "cancelled"
	}
	if _, err := os.Stat(outPath); err == nil {
		ext := filepath.Ext(outPath)
		base := strings.TrimSuffix(outPath, ext)
		for c := 1; ; c++ {
			cand := fmt.Sprintf("%s (%d)%s", base, c, ext)
			if _, serr := os.Stat(cand); os.IsNotExist(serr) {
				outPath = cand
				break
			}
		}
	}
	if err := atomicWriteFile(outPath, []byte(jsonData)); err != nil {
		return err.Error()
	}
	return "success"
}

func (a *App) RestoreData() string {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Restore Backup",
		Filters: []runtime.FileFilter{
			{DisplayName: "JSON Files (*.json)", Pattern: "*.json"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || path == "" {
		return "cancelled"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "error: " + err.Error()
	}
	return string(data)
}

func (a *App) SelectFolder() string {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Folder",
	})
	if err != nil {
		return ""
	}
	return dir
}

func (a *App) GetAutoBackupSettings() map[string]interface{} {
	cfg := loadAppConfig()
	return map[string]interface{}{
		"enabled": cfg.AutoBackupEnabled,
		"folder":  cfg.AutoBackupFolder,
	}
}

func (a *App) CheckBackupFolder(path string) map[string]interface{} {
	p := strings.Trim(strings.TrimSpace(path), `"'`)
	if p == "" {
		return map[string]interface{}{"ok": false}
	}
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	p = filepath.Clean(os.ExpandEnv(p))
	if p == "" || p == "." {
		return map[string]interface{}{"ok": false}
	}
	created := false
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		if mkErr := os.MkdirAll(p, 0o755); mkErr != nil {
			return map[string]interface{}{"ok": false}
		}
		created = true
	}
	probe := filepath.Join(p, ".todo_write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return map[string]interface{}{"ok": false}
	}
	_ = os.Remove(probe)
	return map[string]interface{}{"ok": true, "folder": p, "created": created}
}

func (a *App) BackupFolderHealth() map[string]interface{} {
	cfg := loadAppConfig()
	if !cfg.AutoBackupEnabled {
		return map[string]interface{}{"ok": true, "enabled": false}
	}
	if miss := customBackupFolderMissing(); miss != "" {
		return map[string]interface{}{"ok": false, "reason": "missing", "folder": miss}
	}
	folder := getBackupFolder()
	_ = os.MkdirAll(folder, 0o755)
	probe := filepath.Join(folder, ".todo_write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return map[string]interface{}{"ok": false, "reason": "unwritable", "folder": folder}
	}
	_ = os.Remove(probe)
	return map[string]interface{}{"ok": true, "folder": folder}
}

func (a *App) SetAutoBackupSettings(enabled bool, folder string) bool {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	cfg := loadAppConfig()
	cfg.AutoBackupEnabled = enabled
	if folder != "" {
		if st, err := os.Stat(folder); err == nil && st.IsDir() {
			cfg.AutoBackupFolder = folder
		}
	}
	saveAppConfig(cfg)
	return true
}

func (a *App) saveFileCandidates() []SaveFileCandidate {
	var cands []SaveFileCandidate
	folder := getBackupFolder()
	if entries, err := os.ReadDir(folder); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			fn := e.Name()
			kind, day := "", ""
			if m := reAutoBackup.FindStringSubmatch(fn); m != nil {
				kind, day = "auto", m[1]
			} else if s := reSafetyCopy.FindStringSubmatch(fn); s != nil {
				if s[1] == "Reset" {
					kind = "reset"
				} else {
					kind = "restore"
				}
				day = s[2]
			} else if k := reKeptBackup.FindStringSubmatch(fn); k != nil {
				kind, day = "kept", k[1]
			} else if fn == legacyAutoName {
				kind = "legacy"
			}
			if kind == "" {
				continue
			}
			p := filepath.Join(folder, fn)
			info, err := os.Stat(p)
			if err != nil || info.IsDir() || info.Size() <= 2 {
				continue
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			var d map[string]interface{}
			if json.Unmarshal(raw, &d) != nil || d == nil {
				continue
			}
			if d["tasks"] == nil || d["subjects"] == nil || payloadIsEmpty(d) {
				continue
			}
			tc, sc := payloadCounts(d)
			if day == "" {
				day = info.ModTime().Format("2006-01-02")
			}
			cands = append(cands, SaveFileCandidate{
				ID: fn, Kind: kind, Path: p, MTime: info.ModTime(), Day: day, Tasks: tc, Subjects: sc,
			})
		}
	}

	for _, p := range []string{getStatePath(), getStateBakPath()} {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var d map[string]interface{}
		if json.Unmarshal(raw, &d) == nil && len(d) > 0 {
			tc, sc := stateCounts(d)
			cands = append(cands, SaveFileCandidate{
				ID: "state", Kind: "state", Path: p, MTime: info.ModTime(),
				Day: info.ModTime().Format("2006-01-02"), Tasks: tc, Subjects: sc,
			})
			break
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		return cands[i].MTime.After(cands[j].MTime)
	})
	return cands
}

func (a *App) ListSaveFiles() []SaveFileSummary {
	cands := a.saveFileCandidates()
	out := make([]SaveFileSummary, 0, len(cands))
	for _, c := range cands {
		out = append(out, SaveFileSummary{
			ID:       c.ID,
			Kind:     c.Kind,
			File:     filepath.Base(c.Path),
			Folder:   filepath.Dir(c.Path),
			Day:      c.Day,
			Time:     c.MTime.Format("03:04 PM"),
			Modified: c.MTime.Format("2006-01-02 03:04 PM"),
			Tasks:    c.Tasks,
			Subjects: c.Subjects,
		})
	}
	return out
}

func (a *App) FindSaveFile() map[string]interface{} {
	files := a.ListSaveFiles()
	if len(files) == 0 {
		return map[string]interface{}{"found": false}
	}
	return map[string]interface{}{
		"found":  true,
		"count":  len(files),
		"folder": files[0].Folder,
		"files":  files,
	}
}

func (a *App) DeleteSaveFile(fileID string) bool {
	folder, _ := filepath.Abs(getBackupFolder())
	for _, c := range a.saveFileCandidates() {
		if c.ID == fileID && c.Kind != "state" {
			absP, _ := filepath.Abs(c.Path)
			if !strings.EqualFold(filepath.Dir(absP), folder) {
				return false
			}
			return os.Remove(absP) == nil
		}
	}
	return false
}

func (a *App) ReadSaveFile(fileID string) string {
	for _, c := range a.saveFileCandidates() {
		if c.ID == fileID || c.Kind == fileID {
			if data, err := os.ReadFile(c.Path); err == nil {
				return string(data)
			}
		}
	}
	return ""
}

func (a *App) SavePreResetBackup(jsonData, reason string) string {
	var d map[string]interface{}
	if json.Unmarshal([]byte(jsonData), &d) != nil || payloadIsEmpty(d) {
		return "empty"
	}
	if customBackupFolderMissing() != "" {
		return "error"
	}
	folder := getBackupFolder()

	a.fileMu.Lock()
	defer a.fileMu.Unlock()

	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "error"
	}
	label := "Reset"
	if strings.EqualFold(reason, "restore") {
		label = "Restore"
	}
	name := fmt.Sprintf("MyToDo_Before%s_%s.json", label, time.Now().Format("2006-01-02_15-04-05"))
	if err := atomicWriteFile(filepath.Join(folder, name), []byte(jsonData)); err != nil {
		return "error"
	}

	prefix := "MyToDo_Before" + label + "_"
	if entries, err := os.ReadDir(folder); err == nil {
		var mine []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && reSafetyCopy.MatchString(e.Name()) {
				mine = append(mine, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(mine)))
		for i := safetyKeep; i < len(mine); i++ {
			_ = os.Remove(filepath.Join(folder, mine[i]))
		}
	}
	return "saved:" + name
}

func (a *App) KeepSaveFiles() map[string]interface{} {
	kept := 0
	folder := getBackupFolder()

	a.fileMu.Lock()
	defer a.fileMu.Unlock()

	stamp := time.Now().Format("15-04-05")
	if entries, err := os.ReadDir(folder); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			fn := e.Name()
			src := filepath.Join(folder, fn)
			day := ""
			if m := reAutoBackup.FindStringSubmatch(fn); m != nil {
				day = m[1]
			} else if fn == legacyAutoName {
				if info, err := os.Stat(src); err == nil {
					day = info.ModTime().Format("2006-01-02")
				}
			} else {
				continue
			}
			raw, err := os.ReadFile(src)
			if err != nil {
				continue
			}
			var d map[string]interface{}
			if json.Unmarshal(raw, &d) != nil || payloadIsEmpty(d) {
				continue
			}
			dst := filepath.Join(folder, fmt.Sprintf("MyToDo_Kept_%s_%s.json", day, stamp))
			for n := 1; ; n++ {
				if _, err := os.Stat(dst); os.IsNotExist(err) {
					break
				}
				dst = filepath.Join(folder, fmt.Sprintf("MyToDo_Kept_%s_%s_%d.json", day, stamp, n))
			}
			if os.Rename(src, dst) == nil {
				kept++
			}
		}
	}

	if kept == 0 {
		for _, p := range []string{getStatePath(), getStateBakPath()} {
			payload := stateFileToPayload(p)
			if payload == nil {
				continue
			}
			day := time.Now().Format("2006-01-02")
			if info, err := os.Stat(p); err == nil {
				day = info.ModTime().Format("2006-01-02")
			}
			dst := filepath.Join(folder, fmt.Sprintf("MyToDo_Kept_%s_%s.json", day, stamp))
			for n := 1; ; n++ {
				if _, err := os.Stat(dst); os.IsNotExist(err) {
					break
				}
				dst = filepath.Join(folder, fmt.Sprintf("MyToDo_Kept_%s_%s_%d.json", day, stamp, n))
			}
			if data, err := json.MarshalIndent(payload, "", "  "); err == nil {
				if atomicWriteFile(dst, data) == nil {
					kept++
				}
			}
			break
		}
	}
	return map[string]interface{}{"kept": kept}
}

func (a *App) PerformAutoBackup(jsonData string) interface{} {
	cfg := loadAppConfig()
	if !cfg.AutoBackupEnabled {
		return false
	}
	folder := cfg.AutoBackupFolder
	if folder == "" {
		folder = getDataDir()
	}
	var d map[string]interface{}
	if json.Unmarshal([]byte(jsonData), &d) != nil || payloadIsEmpty(d) {
		return false
	}
	if customBackupFolderMissing() != "" {
		return "error"
	}

	a.fileMu.Lock()
	defer a.fileMu.Unlock()

	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "error"
	}
	migrateLegacyBackup(folder)
	backupFile := filepath.Join(folder, "MyToDo_AutoBackup_"+time.Now().Format("2006-01-02")+".json")
	if err := atomicWriteFile(backupFile, []byte(jsonData)); err != nil {
		return "error"
	}
	rotateAutoBackups(folder)
	return true
}

// =====================================================================
// STATE MIRROR, ICONS & SYSTEM INTEGRATION
// =====================================================================
func (a *App) SaveState(jsonStr string) bool {
	a.fileMu.Lock()
	defer a.fileMu.Unlock()

	var d map[string]interface{}
	if json.Unmarshal([]byte(jsonStr), &d) != nil || len(d) == 0 {
		return false
	}
	path := getStatePath()
	bak := getStateBakPath()

	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		bakInfo, bakErr := os.Stat(bak)
		if bakErr != nil || time.Since(bakInfo.ModTime()) > 10*time.Minute {
			if prev, rerr := os.ReadFile(path); rerr == nil {
				_ = os.WriteFile(bak, prev, 0o644)
			}
		}
	}
	return atomicWriteFile(path, []byte(jsonStr)) == nil
}

func (a *App) LoadState() string {
	for _, p := range []string{getStatePath(), getStateBakPath()} {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var d map[string]interface{}
		if json.Unmarshal(raw, &d) == nil && len(d) > 0 {
			return string(raw)
		}
	}
	return ""
}

func (a *App) ClearState() bool {
	for _, p := range []string{getStatePath(), getStateBakPath(), getStatePath() + ".tmp"} {
		_ = os.Remove(p)
	}
	return true
}

// PickImageFile lets the user choose a picture for a link icon. It only reads a local file.
// Returns "" when cancelled, "error:..." on failure, otherwise a data URL (the page shrinks it to icon size).
func (a *App) PickImageFile() string {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose an icon image",
		Filters: []runtime.FileFilter{
			{DisplayName: "Images", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.bmp;*.ico;*.svg"},
		},
	})
	if err != nil || path == "" {
		return ""
	}
	mime := map[string]string{
		".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
		".webp": "image/webp", ".bmp": "image/bmp", ".ico": "image/x-icon", ".svg": "image/svg+xml",
	}[strings.ToLower(filepath.Ext(path))]
	if mime == "" {
		return "error:This file type is not supported."
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return "error:The file could not be read."
	}
	if st.Size() > 10<<20 {
		return "error:The image is larger than 10 MB."
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "error:The file could not be read."
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func (a *App) OpenPathOrURL(target string) bool {
	return openPathOrURLSafe(target)
}

func (a *App) UpdateTrayCount(count int, isOverdue bool, overdueCount int) {
	a.mu.Lock()
	a.todayCount = count
	a.isOverdue = isOverdue
	a.overdueCount = overdueCount
	t := a.tray
	a.mu.Unlock()
	if t != nil {
		t.SetOverdueCount(overdueCount)
		t.UpdateBadge(count, isOverdue)
	}
}

func (a *App) SendNotification(title, message string, isTest bool) bool {
	a.mu.Lock()
	t := a.tray
	a.mu.Unlock()
	if t == nil {
		return false
	}
	return t.SendNotification(title, message, isTest)
}

func (a *App) GetStartupStatus() bool {
	return getStartupStatusReg()
}

func (a *App) SetStartupStatus(enable bool) bool {
	return setStartupStatusReg(enable)
}

func (a *App) GetStartMinimized() bool {
	return loadAppConfig().StartMinimized
}

func (a *App) SetStartMinimized(enable bool) bool {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	cfg := loadAppConfig()
	cfg.StartMinimized = enable
	saveAppConfig(cfg)

	a.mu.Lock()
	defer a.mu.Unlock()
	if enable {
		if a.tray == nil {
			a.tray = StartSystemTray(a, a.todayCount, a.isOverdue)
		}
	} else {
		if a.tray != nil {
			a.tray.Stop()
			a.tray = nil
		}
	}
	return true
}

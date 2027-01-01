# To Do Dashboard v2.5 — Smart Study & Task Manager (Go + Wails v2)

<img width="2986" height="1280" alt="todo" src="https://github.com/user-attachments/assets/be8fea14-ae55-477c-aec9-af625ca30c6a" />



Native Windows desktop edition of **To Do Dashboard**, ported cleanly from Python (`pywebview` + `pystray` + `PIL`) to **Go 1.22 + Wails v2** (Zero-CGO) for low RAM usage and fast startup, with 100% feature parity.

## Key Highlights
* **Frameless Dark Studio UI:** Native Windows titlebar (mini icon & title text) removed and replaced with a clean top drag strip and custom Minimize / Maximize / Close buttons (no layout crowding).
* **Complete Feature Parity:**
  * Subjects, drag-and-drop tab reordering, custom colors, and per-subject Quick Websites & Folders, with your own icon images. The app itself makes no internet requests.
  * Spaced Repetition System (custom methods, per-subject weekday skip rules, daily limits, stop-after-date rules).
  * Interactive Task Calendar, Trash Bin (24-hour recovery + deleted subject groups), Shortcuts, Guided Tour, and Sound Effects.
  * Dynamic System Tray Badge (today's remaining task count, red overdue indicator, mute toggle, native Windows notifications).
  * Multi-layer Data Safety: disk state mirror (`app_state.json`), 3-day rotating auto-backups, pre-reset/pre-restore safety copies, and one-click Save Files restore.
  * Windows Startup (`HKCU\...\Run` with `--startup`), Start Minimized to Tray, and Single Instance Lock.
  * PID-verified Win32 window lookups (never interferes with File Explorer or other windows).

<img width="1439" height="864" alt="Untitled 10 " src="https://github.com/user-attachments/assets/877840ac-a461-488d-a908-41ba243594b5" />

## Build Standalone EXE
1. Ensure **Go 1.22+** and **Wails CLI v2** (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`) are installed.
2. Double-click **`build.bat`**.
3. Output executable: **`build\bin\ToDoDashboard.exe`** (includes version metadata `2.5.0.0`).

---
Developed by **Ariexis** (Chandula Prasad) · © 2026 Ariexis. All rights reserved.

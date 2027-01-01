@echo off
echo ===================================================
echo   To Do Dashboard v2.5 (Go + Wails v2) Builder
echo ===================================================
echo.
echo [1/2] Downloading Go dependencies (go mod tidy)...
go mod tidy
if errorlevel 1 (
    echo ERROR: go mod tidy failed. Make sure Go 1.22+ is installed.
    pause
    exit /b 1
)

echo.
echo [2/2] Building Windows EXE with Wails v2 (No CGO needed!)...
wails build -clean -webview2 error
if errorlevel 1 (
    echo ERROR: wails build failed. Make sure Wails CLI is installed:
    echo   go install github.com/wailsapp/wails/v2/cmd/wails@latest
    pause
    exit /b 1
)

echo.
echo ===================================================
echo   BUILD SUCCESSFUL!
echo   EXE: build\bin\ToDoDashboard.exe
echo ===================================================
pause

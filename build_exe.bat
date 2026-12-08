@echo off
setlocal
set "PATH=C:\Program Files\Go\bin;%USERPROFILE%\go\bin;%PATH%"
where go >nul 2>&1
if errorlevel 1 (
  echo Go toolchain was not found.
  exit /b 2
)
where wails >nul 2>&1
if errorlevel 1 (
  echo Wails CLI was not found.
  exit /b 2
)
go run ./cmd/build %*
exit /b %errorlevel%

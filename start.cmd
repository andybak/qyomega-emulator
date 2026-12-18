@echo off
rem Start the emulator and open it in the default browser (Windows).
rem Arguments go to `emu serve`, for example: start.cmd --fresh 127.0.0.1:8101
setlocal
cd /d "%~dp0"

rem Rebuild when Go is available (quick when nothing changed); otherwise use
rem the emu.exe built earlier.
where go >nul 2>nul
if not errorlevel 1 (
	go build -o emu.exe . || exit /b 1
) else if not exist emu.exe (
	echo Go is not installed and there is no emu.exe here: see README.md, step 1
	exit /b 1
)

set "ADDR=127.0.0.1:8100"
for %%A in (%*) do call :addr "%%~A"
set "URL=http://%ADDR%/"

rem Open the page once the server answers (at most 30 seconds), while the
rem server runs in this window so Ctrl+C stops it.
start "" /b powershell -NoProfile -Command "$h, $p = '%ADDR%'.Split(':'); for ($i = 0; $i -lt 60; $i++) { try { (New-Object Net.Sockets.TcpClient($h, [int]$p)).Close(); break } catch { Start-Sleep -Milliseconds 500 } }; Start-Process '%URL%'"

emu.exe serve %*
exit /b %errorlevel%

:addr
set "ARG=%~1"
if not "%ARG:~0,1%"=="-" set "ADDR=%ARG%"
exit /b 0

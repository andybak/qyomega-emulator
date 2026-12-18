#!/bin/sh
# Start the emulator and open it in the default browser (macOS and Linux).
# Arguments go to `emu serve`, for example: ./start.sh --fresh 127.0.0.1:8101
set -e
cd "$(dirname "$0")"

# Rebuild when Go is available (quick when nothing changed); otherwise use the
# emu built earlier.
if command -v go >/dev/null 2>&1; then
	go build -o emu .
elif [ ! -x ./emu ]; then
	echo "Go is not installed and there is no emu here: see README.md, step 1" >&2
	exit 1
fi

addr=127.0.0.1:8100
for arg in "$@"; do
	case "$arg" in
	-*) ;;
	*) addr=$arg ;;
	esac
done
url="http://$addr/"

# Open the page once the server answers (at most 30 seconds), while the server
# runs in the foreground so Ctrl+C stops it.
(
	i=0
	while [ $i -lt 60 ]; do
		if curl -s -o /dev/null "$url" 2>/dev/null; then
			break
		fi
		sleep 0.5
		i=$((i + 1))
	done
	if command -v open >/dev/null 2>&1; then
		open "$url"
	elif command -v xdg-open >/dev/null 2>&1; then
		xdg-open "$url" >/dev/null 2>&1
	else
		echo "open $url in your browser"
	fi
) &

exec ./emu serve "$@"

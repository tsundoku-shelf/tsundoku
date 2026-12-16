#!/bin/sh
# Tsundoku container entrypoint (runs under tini).
#
# Started as root (the default): use PUID/PGID (default 1000/1000), take ownership of the data
# directory when needed, then drop privileges and run tsundoku. Started as a normal user (compose
# "user:"): just run tsundoku. Library and download folders are never touched.
set -eu

if [ "$(id -u)" != "0" ]; then
	exec tsundoku "$@"
fi

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"
DATA="${TSUNDOKU_DATA_DIR:-/data}"

case "$PUID$PGID" in
*[!0-9]*) echo "tsundoku: PUID and PGID must be numbers" >&2; exit 1 ;;
esac

if [ "$PUID" = "0" ]; then
	echo "tsundoku: PUID=0 runs as root; set PUID/PGID to your library owner to run unprivileged" >&2
	exec tsundoku "$@"
fi

if [ "$(id -u tsundoku)" != "$PUID" ] || [ "$(id -g tsundoku)" != "$PGID" ]; then
	groupmod -o -g "$PGID" tsundoku
	usermod -o -u "$PUID" -g "$PGID" tsundoku
fi

mkdir -p "$DATA"
# Existing installs have a root-owned data directory: fix it once, when the top level differs.
# Some bind mounts (Docker Desktop on Windows/macOS) ignore chown; a marker keeps us from walking the
# whole directory again on every start there.
MARKER="$DATA/.tsundoku-owner"
if [ "$(stat -c '%u:%g' "$DATA")" != "$PUID:$PGID" ] && [ "$(cat "$MARKER" 2>/dev/null || true)" != "$PUID:$PGID" ]; then
	echo "tsundoku: setting owner of $DATA to $PUID:$PGID"
	chown -R "$PUID:$PGID" "$DATA" || echo "tsundoku: could not change the owner of $DATA; fix it on the host" >&2
	echo "$PUID:$PGID" > "$MARKER" || true
fi

# Calibre needs a writable home.
mkdir -p /home/tsundoku
chown "$PUID:$PGID" /home/tsundoku || true

export HOME=/home/tsundoku USER=tsundoku LOGNAME=tsundoku
exec setpriv --reuid="$PUID" --regid="$PGID" --init-groups tsundoku "$@"

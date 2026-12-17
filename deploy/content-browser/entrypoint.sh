#!/bin/bash
# Starts the X display, the VNC server on it (local only), noVNC on 6080
# for aemarket's browser view, and the worker. If any of them exits, the
# container exits and Kubernetes starts it again.
set -eu

Xvfb "${DISPLAY}" -screen 0 "${SCREEN}" -nolisten tcp &
for i in $(seq 1 50); do
  [ -e "/tmp/.X11-unix/X${DISPLAY#:}" ] && break
  sleep 0.1
done
x11vnc -display "${DISPLAY}" -forever -shared -nopw -localhost -rfbport 5900 -quiet &
websockify --web /usr/share/novnc 6080 localhost:5900 &
aemarket-browser "$@" &

# Exit with the first process that stops.
wait -n
exit 1

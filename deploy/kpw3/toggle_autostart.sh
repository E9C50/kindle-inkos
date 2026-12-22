#!/bin/sh
# Enable or disable safe Upstart autostart on jailbroken KPW3
ACTION="$1"
SRC="/mnt/us/inkos/inkos-autostart.conf"
DST="/etc/upstart/inkos-autostart.conf"

case "$ACTION" in
  enable)
    mntroot rw
    cp "$SRC" "$DST"
    chmod 644 "$DST"
    mntroot ro
    eips 0 38 "InkOS autostart ENABLED (kill switch: /mnt/us/DISABLE_INKOS)"
    ;;
  disable)
    mntroot rw
    rm -f "$DST"
    mntroot ro
    eips 0 38 "InkOS autostart DISABLED"
    ;;
  *)
    echo "Usage: $0 {enable|disable}"
    exit 1
    ;;
esac

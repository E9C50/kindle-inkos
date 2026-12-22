#!/bin/sh
# Uninstall KindleInkOS 2.0 Standalone Direct Boot and restore 100% untouched stock Amazon Kindle boot

set -e
export PATH="/var/local/kmc/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH}"

ROOT_BACKUP_DIR="/etc/upstart/inkos_backup"
USB_BACKUP_DIR="/mnt/us/inkos/stock_upstart_backup"

eips 0 38 "Restoring stock Kindle boot sequence...                    " 2>/dev/null || true

mntroot rw
rm -f /etc/upstart/kindle-inkos-standalone.conf
rm -f /etc/upstart/inkos-autostart.conf
rm -f /etc/upstart/lab126_gui.override /etc/upstart/framework.override /etc/upstart/otaupd.override

for svc in lab126_gui framework otaupd; do
    if [ -f "${ROOT_BACKUP_DIR}/${svc}.conf" ]; then
        cp "${ROOT_BACKUP_DIR}/${svc}.conf" "/etc/upstart/${svc}.conf"
        chmod 644 "/etc/upstart/${svc}.conf"
    elif [ -f "${USB_BACKUP_DIR}/${svc}.conf" ]; then
        cp "${USB_BACKUP_DIR}/${svc}.conf" "/etc/upstart/${svc}.conf"
        chmod 644 "/etc/upstart/${svc}.conf"
    fi
done

initctl reload-configuration 2>/dev/null || true
sync
mntroot ro

eips 0 38 "Stock Kindle boot RESTORED! Reboot to return to Amazon UI. " 2>/dev/null || true

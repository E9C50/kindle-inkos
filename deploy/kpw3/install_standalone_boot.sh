#!/bin/sh
# Install KindleInkOS 2.0 True Standalone Direct Boot on jailbroken Kindle Paperwhite 3 (Wario)
# Works on BOTH Upstart 0.6.x and 1.x (no fragile .override assumption).
# After installation, KPW3 boots directly into KindleInkOS without ever launching Amazon's Java UI.
#
# 100% Reversible & Brick-Safe:
#   - Untouched stock backups stored in /etc/upstart/inkos_backup/ and /mnt/us/inkos/stock_upstart_backup/
#   - Recovery: plug USB into PC, create empty file DISABLE_INKOS in Kindle root, reboot.
#   - Uninstall: run /mnt/us/inkos/uninstall_standalone_boot.sh

set -e
export PATH="/var/local/kmc/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH}"

INKOS_DIR="/mnt/us/inkos"
SRC_CONF="${INKOS_DIR}/kindle-inkos-standalone.conf"
USB_BACKUP_DIR="${INKOS_DIR}/stock_upstart_backup"
ROOT_BACKUP_DIR="/etc/upstart/inkos_backup"
LOG_FILE="${INKOS_DIR}/standalone_install.log"

log_msg() {
    echo "[InkOS-Install] $1" | tee -a "${LOG_FILE}"
    eips 0 38 "$1                                        " 2>/dev/null || true
}

if [ ! -f "${INKOS_DIR}/inkos-arm" ] || [ ! -f "${SRC_CONF}" ]; then
    log_msg "ERROR: missing inkos-arm or standalone conf in /mnt/us/inkos"
    exit 1
fi

log_msg "Installing KindleInkOS 2.0 standalone direct boot..."

mkdir -p "${USB_BACKUP_DIR}"

# Extract full start-on stanza (handles both single-line and multi-line `start on ( ... )`)
extract_start_stanza() {
    awk '
        BEGIN { in_s = 0; depth = 0 }
        /^start on[ \t]/ {
            in_s = 1
            print
            tmp = $0
            o = gsub(/\(/, "(", tmp)
            c = gsub(/\)/, ")", tmp)
            depth = o - c
            if (depth <= 0) { exit }
            next
        }
        in_s {
            print
            tmp = $0
            o = gsub(/\(/, "(", tmp)
            c = gsub(/\)/, ")", tmp)
            depth += o - c
            if (depth <= 0) { exit }
        }
    ' "$1"
}

# Replace start-on stanza with `start on inkos_start_stock_ui` (never auto-runs on boot,
# yet `initctl emit inkos_start_stock_ui` or `start <svc>` still boots stock UI instantly!)
rewrite_to_manual_event() {
    awk '
        BEGIN { in_s = 0; depth = 0; replaced = 0 }
        !replaced && /^start on[ \t]/ {
            in_s = 1
            replaced = 1
            print "# Disabled at boot by KindleInkOS 2.0 (restore via uninstall_standalone_boot.sh)"
            print "start on inkos_start_stock_ui"
            tmp = $0
            o = gsub(/\(/, "(", tmp)
            c = gsub(/\)/, ")", tmp)
            depth = o - c
            if (depth <= 0) { in_s = 0 }
            next
        }
        in_s {
            tmp = $0
            o = gsub(/\(/, "(", tmp)
            c = gsub(/\)/, ")", tmp)
            depth += o - c
            if (depth <= 0) { in_s = 0 }
            next
        }
        { print }
    ' "$1" > "$2"
}

mntroot rw
mkdir -p "${ROOT_BACKUP_DIR}"

# Always preserve untouched original stock Upstart jobs before any modification
for svc in lab126_gui framework otaupd; do
    if [ -f "/etc/upstart/${svc}.conf" ]; then
        if [ ! -f "${ROOT_BACKUP_DIR}/${svc}.conf" ]; then
            cp "/etc/upstart/${svc}.conf" "${ROOT_BACKUP_DIR}/${svc}.conf"
        fi
        if [ ! -f "${USB_BACKUP_DIR}/${svc}.conf" ]; then
            cp "${ROOT_BACKUP_DIR}/${svc}.conf" "${USB_BACKUP_DIR}/${svc}.conf"
        fi
    fi
done

# Match this exact KPW3 firmware's real GUI boot trigger from stock lab126_gui.conf
TRIGGER_FILE="/tmp/inkos_start_trigger.txt"
rm -f "${TRIGGER_FILE}"
if [ -f "${ROOT_BACKUP_DIR}/lab126_gui.conf" ]; then
    extract_start_stanza "${ROOT_BACKUP_DIR}/lab126_gui.conf" > "${TRIGGER_FILE}"
fi
if [ ! -s "${TRIGGER_FILE}" ]; then
    printf "start on started powerd and started volumd\n" > "${TRIGGER_FILE}"
fi

# Build final /etc/upstart/kindle-inkos-standalone.conf using the real trigger
TMP_STANDALONE="/tmp/kindle-inkos-standalone.conf"
awk -v tf="${TRIGGER_FILE}" '
    /^start on / {
        while ((getline line < tf) > 0) print line
        close(tf)
        next
    }
    { print }
' "${SRC_CONF}" > "${TMP_STANDALONE}"

# Remove legacy delayed autostart if present
rm -f /etc/upstart/inkos-autostart.conf

cp "${TMP_STANDALONE}" /etc/upstart/kindle-inkos-standalone.conf
chmod 644 /etc/upstart/kindle-inkos-standalone.conf
rm -f "${TMP_STANDALONE}" "${TRIGGER_FILE}"

# Rewrite lab126_gui, framework, otaupd to start only on explicit `inkos_start_stock_ui`
for svc in lab126_gui framework otaupd; do
    if [ -f "${ROOT_BACKUP_DIR}/${svc}.conf" ]; then
        rewrite_to_manual_event "${ROOT_BACKUP_DIR}/${svc}.conf" "/etc/upstart/${svc}.conf"
        chmod 644 "/etc/upstart/${svc}.conf"
    fi
done

# Reload and sanity-check Upstart recognized our job; rollback automatically if anything looks wrong
initctl reload-configuration 2>/dev/null || true
if ! initctl list 2>/dev/null | grep -q "kindle-inkos-standalone"; then
    log_msg "WARN: Upstart check failed, rolling back safely to stock boot!"
    rm -f /etc/upstart/kindle-inkos-standalone.conf
    for svc in lab126_gui framework otaupd; do
        if [ -f "${ROOT_BACKUP_DIR}/${svc}.conf" ]; then
            cp "${ROOT_BACKUP_DIR}/${svc}.conf" "/etc/upstart/${svc}.conf"
        fi
    done
    initctl reload-configuration 2>/dev/null || true
    sync
    mntroot ro
    exit 1
fi

sync
mntroot ro

log_msg "Standalone direct boot INSTALLED! Reboot to boot straight into InkOS."
log_msg "Emergency recovery: create /mnt/us/DISABLE_INKOS via USB."

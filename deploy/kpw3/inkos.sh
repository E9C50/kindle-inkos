#!/bin/sh
# KindleInkOS 2.0 - Standalone Userland OS Launcher for Kindle Paperwhite 3 (Wario, Linux 3.0.35)
# Safety guarantees:
#   1. Never flashes kernel/bootloader partitions (100% reversible, zero brick risk)
#   2. Kill switch: touch /mnt/us/DISABLE_INKOS to bypass InkOS and boot stock Amazon UI
#   3. Crash-loop guard: 3 rapid failures automatically restore stock Amazon framework
#   4. Keeps volumd (USB storage), wifid (Wi-Fi), powerd (battery/RTC) running cleanly

export PATH="/var/local/kmc/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH}"
INKOS_DIR="/mnt/us/inkos"
INKOS_BIN="${INKOS_DIR}/inkos-arm"
INKOS_CFG="${INKOS_DIR}/config.json"
LOG_FILE="${INKOS_DIR}/inkos.log"
KILL_SWITCH="/mnt/us/DISABLE_INKOS"
PID_FILE="/var/run/inkos.pid"
STANDALONE_MODE=0

if [ "$1" = "--standalone" ]; then
    STANDALONE_MODE=1
fi

if [ -f "${KILL_SWITCH}" ]; then
    echo "[InkOS] Kill switch detected (${KILL_SWITCH}), restoring stock Amazon UI." >> "${LOG_FILE}"
    initctl emit inkos_start_stock_ui 2>/dev/null || true
    start lab126_gui 2>/dev/null || true
    start framework 2>/dev/null || true
    exit 0
fi

if [ ! -x "${INKOS_BIN}" ]; then
    chmod +x "${INKOS_BIN}" 2>/dev/null || true
fi
# Ensure /mnt/us (vfat) is mounted with exec permission so static ARMv7 ELF can run directly
/bin/mount -o remount,exec /mnt/us 2>/dev/null || true

if [ ! -f "${INKOS_CFG}" ] && [ -f "${INKOS_DIR}/config.example.json" ]; then
    cp "${INKOS_DIR}/config.example.json" "${INKOS_CFG}"
fi

# Prevent duplicate launch
if [ -f "${PID_FILE}" ] && kill -0 "$(cat "${PID_FILE}")" 2>/dev/null; then
    exit 0
fi
echo $$ > "${PID_FILE}"

restore_stock() {
    echo "[InkOS] Restoring stock Amazon UI framework..." >> "${LOG_FILE}"
    lipc-set-prop -i com.lab126.powerd preventScreenSaver 0 2>/dev/null || true
    initctl emit inkos_start_stock_ui 2>/dev/null || true
    start lab126_gui 2>/dev/null || true
    start framework 2>/dev/null || true
    rm -f "${PID_FILE}"
}

prepare_standalone_env() {
    echo "[InkOS] Preparing standalone environment (standalone=${STANDALONE_MODE})..." >> "${LOG_FILE}"
    lipc-set-prop -i com.lab126.powerd preventScreenSaver 1 2>/dev/null || true
    # Keep USB transfer & Wi-Fi hardware daemons available even without Amazon UI
    start volumd 2>/dev/null || true
    start wifid 2>/dev/null || true
    lipc-set-prop -i com.lab126.cmd wirelessEnable 1 2>/dev/null || true
    lipc-set-prop -i com.lab126.wifid enable 1 2>/dev/null || true
    # Proactively open LAN Web Config Portal port (8088) in Kindle's DROP-default iptables
    iptables -D INPUT -p tcp --dport 8088 -j ACCEPT 2>/dev/null || true
    iptables -I INPUT 1 -p tcp --dport 8088 -j ACCEPT 2>/dev/null || true
    # Stopping lab126_gui/framework can send SIGTERM to child launchers; trap during teardown
    trap "" TERM
    for svc in framework lab126_gui webreader otaupd todo tmd scanner indexer; do
        stop "${svc}" 2>/dev/null || true
    done
    sleep 1
    trap 'restore_stock; exit 0' INT TERM
    # Drop filesystem caches after stopping Java CVM to free ~250MB RAM
    sync
    echo 3 > /proc/sys/vm/drop_caches 2>/dev/null || true
}

prepare_standalone_env

cd "${INKOS_DIR}" || exit 1

FAIL_COUNT=0
while true; do
    if [ -f "${KILL_SWITCH}" ]; then
        restore_stock
        exit 0
    fi

    START_TS=$(date +%s)
    "${INKOS_BIN}" -config "${INKOS_CFG}" >> "${LOG_FILE}" 2>&1
    EXIT_CODE=$?
    END_TS=$(date +%s)

    # Normal clean exit (e.g., user tapped "临时返回原厂系统")
    if [ "${EXIT_CODE}" -eq 0 ]; then
        rm -f "${PID_FILE}"
        exit 0
    fi

    ELAPSED=$((END_TS - START_TS))
    if [ "${ELAPSED}" -lt 20 ]; then
        FAIL_COUNT=$((FAIL_COUNT + 1))
    else
        FAIL_COUNT=0
    fi

    echo "[InkOS] Exited with code ${EXIT_CODE} after ${ELAPSED}s (rapid_fails=${FAIL_COUNT})" >> "${LOG_FILE}"

    if [ "${FAIL_COUNT}" -ge 3 ]; then
        echo "[InkOS] Crash-loop guard triggered! Restoring stock Amazon UI." >> "${LOG_FILE}"
        restore_stock
        exit 1
    fi
    sleep 2
done

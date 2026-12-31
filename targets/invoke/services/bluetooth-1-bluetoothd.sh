#!/bin/sh
# title: Bluetooth (bluetoothd)
# title-en: Bluetooth (bluetoothd)
# group: bluetooth
# process: bluetoothd
# ports:
# default: on
# BlueZ 5.50 (bluetoothd) statt des Harman-Bluedroid-Stacks (aus podium.conf entfernt).
# Lädt selbst den Treiber (das tat vorher bluetooth.sh); Kopplungen liegen unter
# /data/afterparty/bluez/var und überstehen Neustarts. Konfiguration: bluez/etc/bluetooth/main.conf.
B=/data/afterparty/bluez
export LD_LIBRARY_PATH=$B/lib DBUS_SYSTEM_BUS_ADDRESS=unix:path=/run/dbus/system_bus_socket
i=0; while [ ! -S /run/dbus/system_bus_socket ] && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done
lsmod | grep -q '^bt8xxx ' || insmod /lib/modules/linux_ver/kernel/arch/arm/mach-berlin/modules/bt_sd8887/bt8xxx.ko \
  fw_name=mrvl/sd8887_bt_a2_new.bin bt_fw_serial=0
# Adapter vorher hochfahren: beim Kaltstart lädt der Chip seine Firmware, das dauert länger, als
# bluetoothd wartet ("Loading LTKs timed out", Adapter bleibt DOWN)
i=0; while [ $i -lt 10 ]; do
  $B/bin/hciconfig hci0 up 2>/dev/null
  $B/bin/hciconfig hci0 | grep -q "UP RUNNING" && break
  sleep 2; i=$((i + 1))
done
# main.conf comes only with install.sh, an update leaves the old one: with "always", bluetoothd would let anybody take the place
# of a paired phone without asking btagent
C=$B/etc/bluetooth/main.conf
! grep -q '^JustWorksRepairing *= *always' $C 2>/dev/null || sed -i 's/^JustWorksRepairing *= *always.*/JustWorksRepairing = confirm/' $C
exec $B/bin/bluetoothd -n

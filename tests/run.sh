#!/bin/sh
# Alle Prüfungen, die ohne Lautsprecher laufen (auch in der CI): Strukturgrenzen, Go (vet, gofmt, Tests mit Race-Detector),
# Klang-Plugin, Hook, Update-Skript, Shell-Syntax (shellcheck, falls vorhanden) und die Weboberfläche (node --check).
#   tests/run.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
fail=0
step(){ printf '\n== %s\n' "$1"; shift; "$@" || { echo "FEHLER: $*"; fail=1; }; }
step "Strukturgrenzen" pipx run tools/structure-check.py
step "Keine Netz- oder Haushaltsangaben" bash tools/leak-check.sh
step "Prüfung auf Netz- und Haushaltsangaben" sh tests/leak_check_test.sh
step "bluez-alsa ohne fdk-aac (Standard)" sh tests/bluez_build_aac_test.sh
step "Programme anderer Projekte: Lizenzen, Quellen" sh tests/third_party_test.sh
for m in wamp lfbus mediaurl wakeword esphomeapi afterpartyd btagent castrecv relsign; do
  [ -d src/$m ] || continue
  step "go vet $m" sh -c "cd src/$m && go vet ./..."
  step "gofmt $m" sh -c "cd src/$m && test -z \"\$(gofmt -l .)\" || { gofmt -l .; exit 1; }"
  step "go test $m" sh -c "cd src/$m && go test -race -count=1 ./..."
done
# int mit 32 bit wie auf dem Gerät (GOARCH=arm): Längen aus Dateien dürfen dort nicht negativ werden
step "Längen aus Dateien auf 32 bit" sh -c "cd src/afterpartyd && GOARCH=386 go test -count=1 -run 'TestParseWAV' ."
step "go vet afterpartyd (Demo)" sh -c "cd src/afterpartyd && go vet -tags demo ./..."
step "Klang-Plugin" sh -c "cc -O2 -Wall -Wextra -Werror -o /tmp/afterparty-eq-test tests/eq_test.c device/src/afterparty-eq.c -lm && /tmp/afterparty-eq-test"
step "Visualizer-Plugin übersetzt" sh -c "cc -shared -fPIC -O2 -Wall -Wextra -Werror -o /tmp/afterparty-tap.so device/src/afterparty-viz-tap.c"
step "Hook" sh tests/hook_test.sh
step "Leiser Start nach Neustart durch die Firmware" sh tests/quiet_boot_test.sh
step "Härtung je Lautsprecher" sh tests/lockdown_test.sh
step "Release: kein veralteter Bau" sh tests/release_stale_test.sh
step "Bau: gleiche Quellen, gleiche Datei" sh tests/build_reproducible_test.sh
step "adb bleibt nach der Installation aus" sh tests/adb_test.sh
step "AirPlay-Passwort" sh tests/airplay_test.sh
step "Spotify-Cache ohne Audiodaten" sh tests/spotify_cache_test.sh
step "Sendspin-Dienst (sendspin-cli, Wechsel)" sh tests/sendspin_service_test.sh
step "ALSA-Mischprotokoll ausgefiltert" sh tests/alsa_quiet_test.sh
step "apply-update.sh" sh tests/apply_update_test.sh
step "Updates: eines zur Zeit, Unterbrechung zurückgenommen" sh tests/update_lock_test.sh
step "Neustart nach Update: Fehler entbehrlicher Schritte" sh tests/update_restart_test.sh
step "Update bis Rückfall (afterpartyd + apply-update.sh)" sh tests/update_rollback_test.sh
step "Umzug älterer Installationen" sh tests/migrate_test.sh
step "Module (setup.sh --module)" sh tests/module_test.sh
step "Paketdateien für Updates erlaubt" sh tests/update_paths_test.sh
step "Release-Signatur vor der Installation" sh tests/verify_release_test.sh
step "Release nachträglich signieren" sh tests/sign_release_test.sh
step "Version aus einer Quelle (nur v-Tags)" sh tests/version_source_test.sh
step "Kanal-Manifest (stable, beta nur vorwärts)" sh tests/make_channel_test.sh
step "Beta-Kanal auf GitHub (gh-Attrappe)" sh tests/publish_beta_test.sh
step "install.sh: Paket, Update-Schlüssel, Einstellungen" sh tests/install_test.sh
step "Erstinstallation (adb, ssh, curl nachgebildet)" sh tests/first_install_test.sh
step "rollout.sh: nacheinander, Halt beim ersten Fehler" sh tests/rollout_test.sh
step "Build: Quellen vom Host laden und prüfen" bash tests/build_fetch_test.sh
step "Soak-Auswertung (Kriterien P1-P6)" sh tests/soak_sendspin_test.sh
step "ELF: schwache Versionsanforderung" sh tests/elf_weak_test.sh
if command -v curl >/dev/null && command -v cc >/dev/null; then
  step "Zielgerät generic (Ende zu Ende)" sh tests/generic_e2e.sh
fi
step "Shell-Syntax" sh -c 'for f in device/afterparty/*.sh device/afterparty/services/*.sh targets/*/*.sh targets/*/services/*.sh targets/*/modules/*/services/*.sh targets/*/modules/*/bin/*; do sh -n "$f" || exit 1; done; for f in *.sh scripts/*.sh tools/*.sh tests/*.sh; do bash -n "$f" || exit 1; done'
if command -v shellcheck >/dev/null; then
  step "shellcheck (Gerät, POSIX sh)" shellcheck -s sh -S warning -e SC3043 device/afterparty/*.sh device/afterparty/services/*.sh targets/*/target.sh targets/*/boot.sh targets/*/setup.sh targets/*/services/*.sh targets/*/modules/*/services/*.sh targets/*/modules/*/bin/*
fi
step "Raum einmessen (Auswertung)" node tests/roomeq_test.js
step "DNS-Felder der Oberfläche" node tests/dnsfields_test.js
step "Home-Assistant-Integration" sh tests/homeassistant/run.sh
# HACS liest die Version aus manifest.json: sie muss die neueste Version in CHANGELOG.md sein.
step "manifest.json-Version = CHANGELOG" sh -c 'm=$(sed -n "s/.*\"version\": *\"\([^\"]*\)\".*/\1/p" custom_components/afterparty/manifest.json); c=$(sed -n "s/^## \[\([0-9][0-9.]*\)\].*/\1/p" CHANGELOG.md | head -n1); [ -n "$m" ] && [ "$m" = "$c" ] || { echo "manifest.json $m, CHANGELOG.md $c"; exit 1; }'
echo
[ $fail = 0 ] && echo "Alles in Ordnung." || echo "Es gibt Fehler."
exit $fail

#!/bin/sh
# Alle Prüfungen, die ohne Lautsprecher laufen, in drei Gruppen (in der CI je ein paralleler Job, ci.yml):
#   checks   Strukturgrenzen, Leak-Check, Workflows und Pins, Shell-Syntax und shellcheck, Klang-Plugin,
#            Weboberfläche (node), Home-Assistant-Integration, ESPHome-API
#   go       go vet, gofmt, go test -race je Modul, 32 bit, Demo
#   scripts  Gerätedienste, Hook, Updates, Installation
#   tests/run.sh [checks|go|scripts ...]   ohne Angabe alle Gruppen
# AFTERPARTY_CI=1 (gesetzt im CI-Image, tools/docker/ci.Dockerfile): eine übersprungene Prüfung ("übersprungen: ...",
# z. B. ein fehlendes Werkzeug) ist ein Fehler, außer bei den als optional markierten. Ohne die Variable wie bisher.
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
GROUPS_ALL="checks go scripts"
fail=0 failed="" LOGS=$(mktemp -d)
trap 'rm -rf "$LOGS"' EXIT
# step <Name> <Befehl...>: Ausgabe wie bisher; ein Fehler wird gemeldet (auf GitHub zusätzlich als Annotation) und am
# Ende aufgelistet. optional <Name> <Befehl...>: darf auch in der CI übersprungen werden.
run_step(){ opt=$1 name=$2; shift 2
  printf '\n== %s\n' "$name"
  t0=$(date +%s) log=$LOGS/step
  { "$@"; echo $? > "$log.rc"; } 2>&1 | tee "$log"
  rc=$(cat "$log.rc") why=""
  [ "$rc" = 0 ] || why="exit $rc"
  if [ -z "$why" ] && [ "${AFTERPARTY_CI:-}" = 1 ] && [ "$opt" = 0 ] && grep -q '^übersprungen' "$log"; then
    why="in CI übersprungen: $(grep -m1 '^übersprungen' "$log")"
  fi
  if [ -n "$why" ]; then
    echo "FEHLER: $name ($why)"
    [ "${GITHUB_ACTIONS:-}" = true ] && echo "::error title=tests/run.sh $GROUP::$name ($why)"
    fail=1 failed="$failed
  $GROUP: $name ($why)"
  fi
  echo "   ($(( $(date +%s) - t0 )) s)"
}
step(){ run_step 0 "$@"; }
optional(){ run_step 1 "$@"; }
# need <Werkzeug...>: übersprungen, wenn eines fehlt (in der CI ein Fehler)
need(){ for c in "$@"; do command -v "$c" >/dev/null || { echo "übersprungen: $c fehlt"; return 1; }; done; }
shellcheck_device(){ need shellcheck || return 0
  shellcheck -s sh -S warning -e SC3043 device/afterparty/*.sh device/afterparty/services/*.sh targets/*/target.sh \
    targets/*/boot.sh targets/*/services/*.sh; }

group_checks(){
step "Überschriften in CHANGELOG.md" scripts/release-notes.sh --check
step "Strukturgrenzen" sh -c 'if [ -n "${STRUCTURE_PY:-}" ]; then "$STRUCTURE_PY" tools/structure-check.py; else pipx run tools/structure-check.py; fi'
step "Keine Netz- oder Haushaltsangaben" bash tools/leak-check.sh
step "Prüfung auf Netz- und Haushaltsangaben" sh tests/leak_check_test.sh
step "GitHub-Workflows: kein Signieren, gepinnt, ohne gespeichertes Token" sh tests/workflows_test.sh
step "Fork: Hinweis, kein Besucherzähler" sh tests/fork_identity_test.sh
step "bluez-alsa ohne fdk-aac (Standard)" sh tests/bluez_build_aac_test.sh
step "Programme anderer Projekte: Lizenzen, Quellen" sh tests/third_party_test.sh
step "Zweig zum Veröffentlichen" sh tests/publish_branch_test.sh
step "drun: Dateien aus Containern gehören dem Aufrufer" sh tests/drun_test.sh
step "Vorgebauter Cross-gcc: nur geprüft geholt" sh tests/toolchain_artifact_test.sh
step "Vorgebauter Cross-gcc passt zu seinen Eingaben (prebuilt-Zeile)" bash tools/ci-sendspin.sh toolchain-check
step "Pins mit upstream vergleichen (ohne Netz)" sh tests/pin_check_test.sh
step "Build: Quellen vom Host laden und prüfen" bash tests/build_fetch_test.sh
step "sendspin-cpp: neues Release prüfen, anheben, Patches" sh tests/sendspin_cpp_bump_test.sh
step "sendspin-cpp: Tests mit den Schaltern des Programms" sh tests/sendspin_cpp_flags_test.sh
step "ELF: schwache Versionsanforderung" sh tests/elf_weak_test.sh
step "Klang-Plugin" sh -c "cc -O2 -Wall -Wextra -Werror -o /tmp/afterparty-eq-test tests/eq_test.c device/src/afterparty-eq.c -lm && /tmp/afterparty-eq-test"
step "Visualizer-Plugin übersetzt" sh -c "cc -shared -fPIC -O2 -Wall -Wextra -Werror -o /tmp/afterparty-tap.so device/src/afterparty-viz-tap.c"
step "Visualizer-Plugin" sh -c "cc -O2 -Wall -Wextra -Werror -o /tmp/afterparty-viztap-prog tests/viztap_test.c && /tmp/afterparty-viztap-prog"
step "Shell-Syntax" sh -c 'for f in device/afterparty/*.sh device/afterparty/services/*.sh targets/*/*.sh targets/*/services/*.sh; do sh -n "$f" || exit 1; done; for f in *.sh scripts/*.sh tools/*.sh tests/*.sh; do bash -n "$f" || exit 1; done'
step "shellcheck (Gerät, POSIX sh)" shellcheck_device
step "Weboberfläche (Syntax)" sh -c "node --check src/afterpartyd/web/app.js && node --check src/afterpartyd/web/core.js && for f in src/afterpartyd/web/pages/*.js; do node --check \$f || exit 1; done && node --check src/afterpartyd/web/roomeq.js && node --check src/afterpartyd/web/dnsfields.js && node --check src/afterpartyd/web/live.js && node --check src/afterpartyd/web/login.js && node --check src/afterpartyd/web/boot.js"
step "Raum einmessen (Auswertung)" node tests/roomeq_test.js
step "DNS-Felder der Oberfläche" node tests/dnsfields_test.js
step "Weboberfläche: nur Geändertes neu zeichnen" node tests/webui_live_test.js
step "Weboberfläche: Speichern" node tests/webui_save_test.js
step "Weboberfläche: Netzausfall" node tests/webui_conn_test.js
step "Weboberfläche: Startseite, Navigation, Rückfragen" node tests/webui_home_test.js
step "Weboberfläche: englisch ohne deutsche Texte (Demo-Dienst)" node tests/webui_lang_test.js
step "Weboberfläche: alle Bedienelemente und Hilfetexte noch da (Demo-Dienst)" node tests/webui_inventory_test.js
step "Weboberfläche: Bereiche, alte Adressen, Anbindungsart, Hinweise (Demo-Dienst)" node tests/webui_sections_test.js
step "Weboberfläche: keine regionalen Vorgaben (Demo-Dienst)" node tests/webui_neutral_test.js
optional "Weboberfläche in Browser-Engines (übersprungen ohne Playwright)" sh tests/browsers/run.sh
step "Home Assistant: Update-Versionen der ESPHome-API" sh tests/homeassistant/run.sh
step "ESPHome-API mit aioesphomeapi" sh tests/esphome/run.sh
}

group_go(){
for m in wamp lfbus mediaurl wakeword esphomeapi afterpartyd btagent castrecv keeper relsign; do
  [ -d src/$m ] || continue
  step "go vet $m" sh -c "cd src/$m && go vet ./..."
  step "gofmt $m" sh -c "cd src/$m && test -z \"\$(gofmt -l .)\" || { gofmt -l .; exit 1; }"
  step "go test $m" sh -c "cd src/$m && go test -race -count=1 ./..."
done
# int mit 32 bit wie auf dem Gerät (GOARCH=arm): Längen aus Dateien dürfen dort nicht negativ werden
step "Längen aus Dateien auf 32 bit" sh -c "cd src/afterpartyd && GOARCH=386 go test -count=1 -run 'TestParseWAV' ."
step "go vet afterpartyd (Demo)" sh -c "cd src/afterpartyd && go vet -tags demo ./..."
}

group_scripts(){
step "Hook" sh tests/hook_test.sh
step "Hook and keeper: services across updates" sh tests/keeper_test.sh
step "Leiser Start nach Neustart durch die Firmware" sh tests/quiet_boot_test.sh
step "Härtung je Lautsprecher" sh tests/lockdown_test.sh
step "Release: kein veralteter Bau" sh tests/release_stale_test.sh
step "Bau: gleiche Quellen, gleiche Datei" sh tests/build_reproducible_test.sh
step "adb bleibt nach der Installation aus" sh tests/adb_test.sh
step "AirPlay-Passwort" sh tests/airplay_test.sh
step "Spotify-Cache ohne Audiodaten" sh tests/spotify_cache_test.sh
step "Snapcast" sh tests/snapcast_test.sh
step "Einrichtung über Bluetooth: Dienst" sh tests/ble_setup_test.sh
step "Sendspin-Dienst (sendspin-cli, Wechsel)" sh tests/sendspin_service_test.sh
step "ALSA-Mischprotokoll ausgefiltert" sh tests/alsa_quiet_test.sh
step "apply-update.sh" sh tests/apply_update_test.sh
step "Updates: eines zur Zeit, Unterbrechung zurückgenommen" sh tests/update_lock_test.sh
step "Neustart nach Update: Fehler entbehrlicher Schritte" sh tests/update_restart_test.sh
step "Update: neuer Hook startet nicht" sh tests/update_start_test.sh
step "Update: ein hängender Schritt, Watchdog als Vorgabe" sh tests/update_guard_test.sh
step "Update bis Rückfall (afterpartyd + apply-update.sh)" sh tests/update_rollback_test.sh
step "Umzug älterer Installationen" sh tests/migrate_test.sh
step "Umbenennung: Umzug auf dem Gerät" sh tests/rename_migrate_test.sh
step "Umbenennung: Update auf der alten Anordnung" sh tests/rename_update_test.sh
step "Paketdateien für Updates erlaubt" sh tests/update_paths_test.sh
step "Release-Signatur vor der Installation" sh tests/verify_release_test.sh
step "Release nachträglich signieren" sh tests/sign_release_test.sh
step "Version aus einer Quelle (nur v-Tags)" sh tests/version_source_test.sh
step "Kanal-Manifest (stable, beta nur vorwärts)" sh tests/make_channel_test.sh
step "Beta-Kanal auf GitHub (gh-Attrappe)" sh tests/publish_beta_test.sh
step "install.sh: Paket, Update-Schlüssel, Einstellungen" sh tests/install_test.sh
step "install.sh: mit Home Assistant oder ohne" sh tests/install_choice_test.sh
step "Erstinstallation (adb, ssh, curl nachgebildet)" sh tests/first_install_test.sh
step "WLAN-Einrichtung: Antworten des Lautsprechers (curl nachgebildet)" sh tests/wifi_setup_test.sh
step "Prüfung nach der Installation: Bluetooth (ssh nachgebildet)" sh tests/verify_install_test.sh
step "rollout.sh: nacheinander, Halt beim ersten Fehler" sh tests/rollout_test.sh
step "Soak-Auswertung (Kriterien P1-P6)" sh tests/soak_sendspin_test.sh
}

groups=${*:-$GROUPS_ALL}
for GROUP in $groups; do
  case " $GROUPS_ALL " in *" $GROUP "*) ;; *) echo "unknown group: $GROUP (one of: $GROUPS_ALL)" >&2; exit 2 ;; esac
  printf '\n######## %s\n' "$GROUP"; "group_$GROUP"
done
echo
if [ $fail = 0 ]; then echo "Alles in Ordnung ($groups)."; else printf 'Es gibt Fehler:%s\n' "$failed"; fi
exit $fail

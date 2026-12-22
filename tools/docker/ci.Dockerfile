# CI-Umgebung: dasselbe Image in GitHub Actions (ci.yml) und lokal (tools/ci-local.sh), gebaut nur aus dem Repository
# (tools/ci-image.sh build). Alles, was tests/run.sh braucht, in festen Versionen:
#   Go           golang:<go-Zeile in tools/pins>, GOTOOLCHAIN=local (lädt nie ein anderes Go)
#   Node         node:22.x (nur das Programm node)
#   Pakete       der Distribution des Basis-Images vom Stand APT_SNAPSHOT (ihr Snapshot-Archiv; tools/pins, Zeile
#                snapshot)
#   Python       venvs aus tools/ci/requirements-*.txt (mit Hashes; neu erzeugen: tools/ci/lock.sh)
#   Go-Module    aller src/*/go.sum, vorab geladen; beim Testen GOPROXY=off
# Läuft als Benutzer ci (nicht root), AFTERPARTY_CI=1: in tests/run.sh ist eine übersprungene Prüfung ein Fehler.
# Kontext: nicht das Repository, sondern der Ordner, den tools/ci-image.sh context zusammenstellt (dieselben Dateien
# ergeben denselben Schlüssel für den Cache der CI).
FROM node:22.24.0-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e AS node
FROM ghcr.io/astral-sh/uv:0.14.0@sha256:63f073253f2826c7776cfd6072c08003422c4ada0ed87c7edc734ad2358f2c7f AS uv

FROM golang:1.26.12@sha256:32e4116251cf38ec753a68834050bf4c973d3fd6678ffc02a0d932d1bcd4b0f3 AS base
ARG APT_SNAPSHOT=20261221T000000Z
# Paketquellen: das Snapshot-Archiv der Distribution des Basis-Images (Name und Release aus /etc/os-release) zum
# festen Stand. Ist es nicht erreichbar (oder kennt den Stand nicht), bricht der Bau mit einer klaren Meldung ab,
# statt still auf den laufenden Stand der normalen Paketquellen auszuweichen.
RUN set -eu; . /etc/os-release; A=https://snapshot.$ID.org/archive; \
    rm -f /etc/apt/sources.list.d/*.sources /etc/apt/sources.list; \
    for s in "$ID $VERSION_CODENAME" "$ID $VERSION_CODENAME-updates" "$ID-security $VERSION_CODENAME-security"; do \
      set -- $s; echo "deb [check-valid-until=no] $A/$1/$APT_SNAPSHOT $2 main"; \
    done > /etc/apt/sources.list; \
    echo "debconf debconf/frontend select Noninteractive" | debconf-set-selections; \
    printf 'Acquire::Retries "5";\nAcquire::http::Timeout "60";\nAcquire::https::Timeout "60";\n' > /etc/apt/apt.conf.d/80ci; \
    apt-get update -qq || { echo "ERROR: the package snapshot archive ($A) did not serve $APT_SNAPSHOT (outage or" \
      "unknown date). Re-run later; if it stays down, move the snapshot line in tools/pins to a date it serves." >&2; \
      exit 1; }; \
    apt-get install -y -qq --no-install-recommends \
      alsa-utils binutils busybox bzip2 ca-certificates curl diffutils file git iproute2 openssh-client openssl \
      procps python3 python3-dev python3-venv shellcheck socat unzip xz-utils zip zstd >/dev/null || \
      { echo "ERROR: apt-get install from the package snapshot archive ($A, $APT_SNAPSHOT) failed (see above)." >&2; \
        exit 1; }; \
    rm -rf /var/lib/apt/lists/*
COPY --from=node /usr/local/bin/node /usr/local/bin/node
RUN useradd -m -d /ci -u 1000 -s /bin/bash ci

# Nur für tools/ci/lock.sh: dieselbe Python-Version wie im Image, dazu uv zum Auflösen
FROM base AS lock
COPY --from=uv /uv /usr/local/bin/uv

FROM base
ENV GOTOOLCHAIN=local GOMODCACHE=/opt/gomod GOFLAGS=-modcacherw
COPY tools/ci/ /opt/ci/
RUN set -eu; for v in ha esphome tools; do \
      python3 -m venv /opt/venv/$v; \
      /opt/venv/$v/bin/pip install -q --no-cache-dir --no-deps --require-hashes -r /opt/ci/requirements-$v.txt; \
      /opt/venv/$v/bin/pip check; \
    done
# Go-Module aller src/*/go.sum; dazu die Standardbibliothek vorübersetzt (normal, -race, 386)
COPY src/ /opt/gosrc/
RUN set -eu; for m in /opt/gosrc/*/; do (cd "$m" && go mod download); done; \
    go build std && go build -race std && GOARCH=386 go build std; \
    rm -rf /opt/gosrc; chown -R ci:ci /opt/gomod /root/.cache/go-build 2>/dev/null || :; \
    mkdir -p /ci/.cache && mv /root/.cache/go-build /ci/.cache/ && chown -R ci:ci /ci/.cache
ENV AFTERPARTY_CI=1 GOPROXY=off HA_VENV=/opt/venv/ha ESPHOME_VENV=/opt/venv/esphome \
    STRUCTURE_PY=/opt/venv/tools/bin/python
USER ci
WORKDIR /ci

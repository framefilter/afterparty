# shellcheck shell=bash
# Release-Paket für install.sh: laden (oder aus einer Datei), prüfen, auspacken. Eingebunden, nicht für sich aufzurufen;
# nutzt STAGE, PACKAGE, PREBUILT, AUTOPKG, RELEASES, MODE, UPDKEY und sshd aus install.sh, Meldungen aus lib.sh.

# not_newer A B: Version A ist nicht neuer als B (v1.2.3 oder v1.2.3-4-gabc, wie release.Compare); nicht vergleichbar = Fehler
not_newer(){
  python3 -I -c 'import re,sys
v=[re.fullmatch(r"v?(\d+)\.(\d+)\.(\d+)(?:-(\d+)-g[0-9a-f]+)?",x.strip()) for x in sys.argv[1:3]]
sys.exit(not (all(v) and [int(n or 0) for n in v[0].groups()]<=[int(n or 0) for n in v[1].groups()]))' "$1" "$2"
}
# fetch_prebuilt <Ziel>: Release-Paket laden, prüfen und auspacken
fetch_prebuilt(){
  local dst=$1 api tag="" url sha pub ver cur
  say "Step 7: release package" "Schritt 7: Release-Paket"
  if [ -n "$PACKAGE" ]; then
    [ -f "$PACKAGE" ] && [ -f "$PACKAGE.sig" ] || die "$PACKAGE or $PACKAGE.sig missing" "$PACKAGE oder $PACKAGE.sig fehlt"
    cp "$PACKAGE" "$STAGE/pkg.tar.gz"; cp "$PACKAGE.sig" "$STAGE/pkg.tar.gz.sig"
    info "Package $PACKAGE" "Paket $PACKAGE"
  else
    command -v curl >/dev/null || die "curl is missing" "curl fehlt"
    if [ "$PREBUILT" = latest ]; then api="$RELEASES/latest"; else api="$RELEASES/tags/$PREBUILT"; fi
    local js; js=$(curl -fsSL "$api") || die "release not found ($api)" "Release nicht gefunden ($api)"
    tag=$(printf '%s' "$js" | python3 -c 'import json,sys; print(json.load(sys.stdin)["tag_name"])')
    url=$(printf '%s' "$js" | python3 -c 'import json,sys; print(next(a["browser_download_url"] for a in json.load(sys.stdin)["assets"] if a["name"].endswith("-invoke.tar.gz")))') \
      || die "release $tag has no package" "Release $tag hat kein Paket"
    info "Release $tag" "Release $tag"
    curl -fsSL -o "$STAGE/pkg.tar.gz" "$url" || die "download failed" "Download fehlgeschlagen"
    curl -fsSL -o "$STAGE/pkg.sha256" "$url.sha256" || die "checksum missing" "Prüfsumme fehlt"
    sha=$(awk '{print $1}' "$STAGE/pkg.sha256")
    [ "$(sha256sum "$STAGE/pkg.tar.gz" | awk '{print $1}')" = "$sha" ] || die "checksum does not match" "Prüfsumme stimmt nicht"
    ok "checksum" "Prüfsumme"
    curl -fsSL -o "$STAGE/pkg.tar.gz.sig" "$url.sig" || die "signature missing" "Signatur fehlt"
  fi
  pub=$(pubkey)
  ver=$(scripts/verify-release.sh "$pub" "$STAGE/pkg.tar.gz" "$STAGE/pkg.tar.gz.sig" invoke) \
    || die "signature not valid (key in $UPDKEY)" "Signatur ungültig (Schlüssel in $UPDKEY)"
  [ -z "$tag" ] || [ "$tag" = "$ver" ] || die "release $tag contains a package of version $ver" "Release $tag enthält ein Paket der Version $ver"
  ok "signature ($ver)" "Signatur ($ver)"
  # von selbst gewählt: nie auf eine ältere Version zurück, auch nicht hinter einen eigenen Bau
  if [ $AUTOPKG = 1 ] && [ "$MODE" = update ]; then
    cur=$(sshd 'cat /data/afterparty/VERSION' 2>/dev/null || true)
    not_newer "$cur" "$ver" || die "the speaker runs $cur, the latest release is $ver: build with ./build.sh, or use --prebuilt to install the release anyway" \
      "auf dem Lautsprecher läuft $cur, das neueste Release ist $ver: mit ./build.sh bauen, oder mit --prebuilt trotzdem das Release nehmen"
  fi
  mkdir -p "$dst"; tar --no-same-owner -xzf "$STAGE/pkg.tar.gz" -C "$dst"
  [ "$(cat "$dst/VERSION" 2>/dev/null)" = "$ver" ] || die "VERSION in the package is not the signed one" "VERSION im Paket ist nicht die signierte"
}

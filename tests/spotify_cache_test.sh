printf '#!/bin/sh\nfor a; do echo "$a"; done > "%s/args"; umask > "%s/umask"\n' "$T" "$T" > "$T/d/bin/librespot"
echo '{}' > "$T/d/librespot-cache/credentials.json"; chmod 644 "$T/d/librespot-cache/credentials.json"; chmod 755 "$T/d/librespot-cache"
# Spotify-Anmeldung nur für root lesbar, auch wenn $D einmal nicht 0700 sein sollte; neue Dateien ebenso
check "Cache nur für root (700, Anmeldung 600)" '[ "$(stat -c %a "$T/d/librespot-cache")" = 700 ] && [ "$(stat -c %a "$T/d/librespot-cache/credentials.json")" = 600 ]'
check "librespot startet mit umask 077" '[ "$(cat "$T/umask")" = 0077 ]'

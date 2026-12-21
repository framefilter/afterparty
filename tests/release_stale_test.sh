# Das Paket nennt nur root als Besitzer (auch als Nummer), egal wem die Dateien beim Bau gehören: sonst übernähme
# ein Entpacken als root die Nummer des Bau-Rechners
printf '#!/bin/sh\nmkdir -p "$1/bin" && echo x > "$1/bin/prog" && echo v1.0.0 > "$1/VERSION"\n' > scripts/assemble.sh
bash tools/make-release.sh > out 2>&1
pkg=$(ls dist/*.tar.gz 2>/dev/null | head -n 1)
check "Paket: nur root als Besitzer" '[ -n "$pkg" ] && [ -z "$(tar -tvzf "$pkg" --numeric-owner | awk "\$2 != \"0/0\"")" ] && [ -z "$(tar -tvzf "$pkg" | awk "\$2 != \"root/root\"")" ]'

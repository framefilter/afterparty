#          --without-rollback  install even without space for the rollback copy (then no rollback; by hand only)
PKG=""; KEY=""; SIGNKEY=""; WAIT=900; IPS=(); NOPREV=""
    --without-rollback) NOPREV=" -without-rollback"; shift ;;
    -h|--help) sed -n '2,15p' "$0"; exit 0 ;;
  if ! S "$ip" "$BIN -update-file $rt/$base$NOPREV; rc=\$?; rm -rf -- $rt; exit \$rc"; then

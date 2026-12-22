mkdir -p $T/hang; printf '#!/bin/sh\ncase "$*" in *.pid) sleep 30 ;; esac\nexec /bin/cat "$@"\n' > $T/hang/cat; chmod 755 $T/hang/cat
t0=$(date +%s)
check "PID-Dateien ohne cat gelesen (kein Warten auf ein hängendes Programm)" '[ $(( $(date +%s) - t0 )) -lt 25 ]'

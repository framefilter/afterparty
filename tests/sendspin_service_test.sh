# (SENDSPIN_CLIENT="go"), ohne festen Server (nur sendspin-go sucht per mDNS) oder wenn sendspin-cli fehlt. Ein
# Wechsel des Players wartet nicht: Music Assistant macht aus der neuen Kennung so oder so einen zweiten Player
# (FORK_NOTES.md, Zusammenführen von Hand), Warten hielte nur den Ton auf.
check "keine Vermerk-Datei" '[ ! -e "$T/d/sendspin.client" ]'
check "Wechsel von sendspin-go: sofort, ohne Warten" '[ ! -e "$T/out/sleep" ] && [ "$(ran)" = sendspin-cli ]'
check "Wechsel zurück: sofort" '[ ! -e "$T/out/sleep" ]'

# und rückt vor. Steht in tools/leak-check.allow eine Ausnahme für private Muster (local), baut es nicht.
# Ausnahmen für private Muster gehören in die private Datei: in der veröffentlichten verriete jede, welche öffentliche
# Zeile auf ein privates Muster passt (geprüft im Stand, der veröffentlicht wird, und in der Arbeitskopie)
if { git show "$tip:tools/leak-check.allow" 2>/dev/null; cat tools/leak-check.allow; } | grep -q '^local[[:space:]]'; then
  echo "tools/leak-check.allow has local exceptions: move them to the private allow file (LEAK_ALLOW_FILE); not built" >&2
  exit 1
fi

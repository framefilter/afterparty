# --without-rollback: von Hand auch ohne Platz für die Rücknahme-Kopie (afterpartyd -update-file … -without-rollback);
# ohne die Option nie
speaker 10.0.0.3 "$pub" confirm; : > "$T/cmds"
ro 10.0.0.3 >/dev/null 2>&1
check "ohne Option: mit Rücknahme-Kopie" 'grep -q -- "-update-file" "$T/cmds" && ! grep -q -- "-without-rollback" "$T/cmds"'
speaker 10.0.0.3 "$pub" confirm; : > "$T/cmds"
ro --without-rollback 10.0.0.3 >/dev/null 2>&1
check "--without-rollback an afterpartyd weitergegeben" 'grep -Eq -- "-update-file [^;]*invoke.tar.gz -without-rollback" "$T/cmds"'

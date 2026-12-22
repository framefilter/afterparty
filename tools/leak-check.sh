#!/usr/bin/env bash
# Keine Angaben über ein bestimmtes Netz, einen Haushalt oder eine Person im Repository: Regeln, Ausnahmen und
# Ausgabe in tools/leak-check.py (nur Regel und Ort, nie der Wert).
#   tools/leak-check.sh                     Dateien im Index (auch git add -N) und nicht ignorierte neue Dateien
#   tools/leak-check.sh --history [<revs>]  alle Objekte in <revs> (Standard: alle Refs): Inhalte, auch binäre und aus
#                                           Merges, Dateinamen, Commit- und Tag-Texte, Identitäten, Zeitzonen
#   tools/leak-check.sh --allow-entry <regel> <datei>:<zeile>   Zeile für tools/leak-check.allow ausgeben
# Private Muster: ~/.config/afterparty/leak-patterns und leak-patterns-extra (oder LEAK_PATTERNS_FILE, Dateien mit
# ":" getrennt). Ohne beide (CI) gelten nur die allgemeinen Regeln; fehlt nur eine, warnt die Prüfung (Exit 2).
# Exit 0: nichts gefunden; 1: Funde; 2: unvollständig (Musterdatei fehlt).
exec python3 "$(dirname "$0")/leak-check.py" "$@"

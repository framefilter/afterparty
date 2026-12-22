check "PID-Datei des alten Programms entfällt (keine fremde PID unter dem neuen Namen)" '[ ! -e $T/run/leuchtfeuer-svc-leuchtfeuerd.pid ] && [ ! -e $T/run/afterparty-svc-leuchtfeuerd.pid ]'

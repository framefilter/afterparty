# fremd mit setuid: die Kopie bekommt die Rechte aus der Liste, nie setuid
echo prog > $T/d/bin/suid; chmod 4777 $T/d/bin/suid
(cd $T/d && for f in ./podium.conf ./bin/tausch; do echo "$(sha256sum $f | cut -d" " -f1) 644 $f"; done
  echo "$(sha256sum ./bin/suid | cut -d" " -f1) 4755 ./bin/suid") > $T/d/lib/afterparty-manifest.sha256
chmod 755 $T/d/lib; chmod 644 $T/d/lib/afterparty-manifest.sha256
check "\$D: fremde Datei mit setuid: Kopie 0755 ohne Sonderrechte" '[ "$(cat $T/d/bin/suid)" = prog ] && [ "$(stat -c %a $T/d/bin/suid)" = 755 ]'
# Liste, die für andere schreibbar ist: gilt als nicht da, nichts wird nach ihr ersetzt
echo neu > $T/d/bin/fremd2; chmod 666 $T/d/bin/fremd2
(cd $T/d && echo "$(sha256sum ./bin/fremd2 | cut -d" " -f1) 644 ./bin/fremd2") > $T/d/lib/afterparty-manifest.sha256
chmod 666 $T/d/lib/afterparty-manifest.sha256
rm -f $RL/owners-checked; data_guard
check "\$D: unsichere Prüfsummenliste nicht verwendet: beiseitegelegt" '[ ! -e $T/d/bin/fremd2 ] && ls $T/d/bin/.afterparty-refused.*/fremd2 >/dev/null 2>&1'
rm -rf $T/d/podium.conf $T/d/bin/unbekannt $T/d/bin/gruppe $T/d/bin/tausch $T/d/bin/suid $T/d/gdir $T/d/link-out $T/d/.afterparty-refused.* $T/d/bin/.afterparty-refused.* $T/d/lib $T/swapped $T/tausch.echt

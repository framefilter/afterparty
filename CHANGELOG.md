# Changelog

## [1.1.0] — 2026-12-31

### English

Afterparty no longer assumes Germany, and Home Assistant connects one way only: as an ESPHome device. Some features that worked only for Germany are gone, and so are MQTT and Afterparty's own Home Assistant integration; read the Note before updating.

#### New
- **Home Assistant adds the speaker with one click.** It finds the speaker by itself, sets the encryption key and asks for the room; no address, key or token to enter. The voice assistant is on once the speaker is added.
- **Home Assistant: the *Microphone* switch is now *Mute*, the other way around,** as on Home Assistant Voice. Automations that used `switch.…_microphone` need the new switch.
- **Spotify finds the speaker in busy networks.** With many Spotify devices around, apps ask in several packets, and librespot ignored those, so the speaker could disappear from the list after a minute.
- **The installer asks how you use the speaker:** with Home Assistant (`--ha`: its own web page stays off until you turn it on in Home Assistant) or on its own (`--solo`: web page on, not offered to Home Assistant, Music Assistant off until you switch it on). A scripted first install needs one of the two; updates keep the choice.
- **Sounds: one short list with real names** (*Speaker > Sounds*): start-up, Bluetooth, wake word, alarm, timer, chime, door bell and beep, each replaceable with your own file. The many leftover files of the original software are folded away below.
- **Wake word over music:** *Wake word sensitivity* in Home Assistant has the three levels of Home Assistant Voice, for Hey Jarvis and Okay Nabu. A higher level hears you more easily, and wakes by mistake more often: at the highest level about three times as often as before (measured for Hey Jarvis). Your own wake words keep the limit they came with.
- **Music is almost silent while the speaker listens and answers** (40 dB down, before 20), so that less of it ends up in your question. *Lower music while listening* in Home Assistant changes that; a value you had set yourself stays.
- **The sound after the wake word can be replaced or turned off,** the latter also in Home Assistant (*Wake sound*).
- **The mute button works:** it turns the microphone off and on, and one red light on the ring shows that it is off. Before, only the speaker's own software reacted: the ring showed "muted" while the voice assistant kept listening. While an alarm or timer rings, a press also snoozes or ends that.
- **Setup over Bluetooth (experimental) needs no button press,** and Home Assistant lists the speaker again after a closed or failed try.
- **Installing without Docker and Go.** If nothing is built on your computer, the installer takes the published package and checks its signature with Python alone. Tidal Connect still needs a build.
- **The web page can be switched on and off in Home Assistant** (*Web page*), without a restart. While it is on with a generated password, Home Assistant shows that password (*Web page password*); *New web page password* makes a new one and signs everyone out.
- **Switches in Home Assistant for the music services and for SSH.** Spotify Connect, AirPlay, DLNA, Google Cast, Sendspin, Tidal Connect and Snapcast, as far as installed. *SSH* off closes the port and ends open sessions.
- **SSH is off after a new install.** The installer turns it off when it is done; switch it on in Home Assistant or, new, on the web page (*System > Access & logs*) when you need it. It never turns on by itself any more. Speakers in use keep their setting.
- **Back to the previous version with the reset button:** five short presses within 10 seconds, even when Afterparty's own program is dead. Wait at least 3 minutes after plugging in.
- **A button press on the speaker is needed for the first web password after *Erase all settings*.** Adding an SSH key, switching SSH on, restoring a backup and changing the password ask for the current web password.
- **The sound settings and alarms are in Home Assistant too:** bass, treble, loudness, night mode, room correction (once measured), the highest volume, how far music drops for announcements and how loud they are, whether the newest source plays alone, the timer on the light ring, switching to a better access point, and a switch for each alarm.
- **No more "Entity not found" while adding a speaker.** A speaker whose voice assistant was off showed up without it first; Home Assistant then asked for name and room on the wrong page and stopped with errors. It now opens its voice setup at once. Switching the voice assistant on or off no longer interrupts the connection.
- **UPnP/DLNA is off on new installs.** With it, Home Assistant offered the same speaker twice. Speakers already in use keep their setting; the switch is under *System > Services*.
- ESPHome: what is playing (title, artist), a number that starts a timer, the count of running timers, the alarm state, Wi-Fi packet loss, the time of the last boot, door bell and beep buttons, and the speaker's buttons as event entities (short, double, triple and long press) for automations.
- Briefing: weather in °C or °F (choosing a place in a country that uses °F switches to it), and the spoken time in 12 or 24 hours.
- API keys now work in every mode, also while Home Assistant is connected over ESPHome (scripts, other speakers, Prometheus).
- **Erase all settings:** hold the reset button for about 10 seconds (the light ring turns red and runs down; any button cancels), or use System > Backup & update, which asks for the web password. It erases every setting, login, pairing and key, and the Wi-Fi, and keeps the installed Afterparty; the speaker restarts in setup mode. Then put it on the Wi-Fi, choose a new web password and add it to Home Assistant again. Home Assistant cannot trigger it.

#### Improved
- **The log helps to see why the speaker did not react to its wake word:** how close the word came, if it came close at all, and how loud it was at the microphone in the last ten minutes. Numbers only, never sound.
- **A security review before this release, with its findings fixed** (what is and isn't protected: [SECURITY.md](SECURITY.md)):
  - Only root on the speaker can open the microphone. Before, any program there could, even while it was muted.
  - Bluetooth: nobody can pair while the pairing window is closed, not even a phone that was paired before. BlueZ is now 5.88 and the SSH server Dropbear 2026.95, both with security fixes.
  - Adding the speaker to Home Assistant again makes a generated web password invalid and turns the page off; the next time it gets a new one. A password you set yourself stays.
  - Updates come only through the signed list of releases, and the version must be the one that was offered.
  - The vendor's DNS service no longer runs as root, and programs on the speaker cannot reach the open adb shell or see kernel addresses.
  - *Erase all settings* also deletes older settings and keys in the rollback copy. The settings folder is closed to other programs.
  - A made-up calendar can no longer keep the speaker busy, and a briefing goes on without a part that is late.
  - The diagnostics package also leaves out names of alarms and timers, your own domain, and keys in station addresses.
- **Uninstalling deletes your settings, passwords and pairings.** `--keep` leaves them; the open system would then show them to anyone in your network.
- **Automatic updates at night keep clear of alarms and timers.** None starts while a timer runs or within 30 minutes of an alarm and its sunrise light, also when one was set while the update was loading; it follows later that night.
- **An update is no longer taken back because of a service that was off or failing before it.** An update that could not start says so and can be tried again.
- **The installer's last check says what it is waiting for,** and stops with a hint if the computer has left the speaker's setup network. The experimental setup over Bluetooth no longer counts as a missing part.
- **An update no longer gets stuck on one hanging step.** The speaker stops a step that hangs for a minute, notes it in the log and carries on. Before, it could stay silent until it was unplugged.
- **The hardware watchdog is on by default:** a speaker that hangs restarts by itself. The update switches it on once on speakers already in use; `WATCHDOG="off"` in the settings file turns it off for good.
- **The diagnostics package for bug reports leaves out private details:** location, calendar links, the Wi-Fi name, hardware addresses, what was said and announcement texts. Logs are cleaned the same way.
- Calendars from Outlook and Exchange in any Windows time zone are read at the right time; before, only nine European and North American zones were known.
- The station search offers every country, with none preselected.
- Updates: if the new version does not start at all after an update, the speaker now goes back to the previous version by itself. Before, it did so only when a service kept failing. The ten minutes in which it watches a new version now count only while the speaker is running.
- Two speakers in one network no longer share a name. Harman's system calls every speaker "podium", so Home Assistant, Spotify, AirPlay and the list of other speakers could reach the wrong one. Each speaker now announces its own name, waits for the Wi-Fi if there is none yet, and follows a changed address; Chromecast does the last two as well.
- New installs start neutral: time zone UTC (the installer still takes the computer's zone), an English briefing, international default stations and the BBC news podcast.
- **Programs that play media from the network no longer have full system rights:** radio, podcasts, alarm streams, announcements, uploaded sounds, Google Cast, UPnP/DLNA, Music Assistant (Sendspin), Spotify, AirPlay and Snapcast. A flaw in one of them no longer opens the whole speaker. Pairings, the Spotify login and the player in Music Assistant stay. While the sound goes to a Bluetooth speaker they still run with full rights.

#### Fixed
- *New web page password* in Home Assistant did nothing, without a word, before the web page had been on once. It now turns the page on and shows the new password at once, and no button press on the speaker is needed any more.
- An announcement that played while you talked to the voice assistant brought the music back to full volume before the conversation was over.
- **Many half-open connections no longer block Home Assistant's port.** Clients that have not shown the speaker's key get few places; Home Assistant's connections are never closed for them.
- **Two phones on Bluetooth:** the volume stays with one phone, and the other takes over with the first press of its volume buttons, without a jump in volume. Before, the speaker could keep switching between them.
- Login: under a flood of wrong passwords, attempts beyond a short queue are turned away at once and not counted against you. At most 64 browsers stay signed in.
- Web page: it loads by itself once the speaker answers again; on phones a message no longer covers *Save*; the same backup file can be chosen again after a wrong password; a tone change made just before leaving the page is kept; *Undo* goes away once it can no longer work; more can be used by keyboard and screen reader.
- Google Cast: a player that hangs is stopped for good.
- **A music service that crashes is back at once,** instead of up to 30 seconds later. A small program of its own now starts and watches the services.
- **The speaker does far less in the background.** It used to start over a hundred small programs every 30 seconds just to check that nothing had changed. Now a small program that stays running looks without starting any, and acts only when something did change. A removed firewall rule is noticed within about 10 seconds, and so are settings saved by hand over SSH.
- The background check every 30 seconds starts far fewer programs. It could slow the speaker down for several seconds.
- A hung main program is now really stopped and started again. Before, the speaker only noted it in the log and carried on without it.
- An update installed by hand without a rollback copy that fails halfway says so and no longer leaves its lock behind. Other programs on the speaker can no longer block updates by taking the lock's place.
- Snapcast: failed starts no longer leave more and more waiting programs behind.
- Installer: a user folder with a space in its path and a speaker name with `/` or `&` work; the last check looks at the web page's own port.
- Backup: own sounds longer than about 20 seconds were silently left out. They are in the backup now, and a file too large to restore is refused instead of cut off.
- Firewall: a line without a valid port in `ports.local`, or one saved with a Windows editor, no longer keeps the whole firewall from starting. It is skipped and named in the log. The old rules stay until the new ones are in place.
- The pairing code of Music Assistant is also removed from the diagnostics package and from forwarded log lines, in case one still holds it.
- Web page: saving the *Home Assistant* card or creating an API key no longer puts unsaved voice settings back. *Microphone off* could switch itself on again that way.
- Web page: *Sensitive*, *Normal* and *Relaxed* of the Wi-Fi guard work. A click did nothing, and *Save* kept the old values.
- Web page: on the *Output* page an opened help text stays open, and clicks no longer get lost.
- Bluetooth: with a phone and a Bluetooth speaker as the output connected at once, a volume change of that speaker could move the volume, up to full. Only the phone's changes count now.
- A mistyped release address is refused when it is saved. Before, the speaker's main program crashed on it again and again. A bad server name from the radio directory can no longer crash it either.
- Google Cast: a device that asks but never reads the answers is dropped after two seconds. Before, it could block Cast for everyone.
- Music Assistant (Sendspin): a new player on every speaker, with encryption and a third of the memory, in place of two different ones. It finds Music Assistant by itself. Before, speakers without a server set used an older player that lost sound when the station changed.
- Music Assistant (Sendspin): after a restart or an update a speaker could keep searching for the server and stay unavailable. It now finds it with the first answer.
- Home Assistant's option "Subscribe to logs from the device" works: the speaker's log appears in Home Assistant's log, without passwords, keys and names. Before, the speaker accepted the request and sent nothing.
- Unusual messages of the Linux kernel are kept in the speaker's logs and sent to Home Assistant as warnings. After a crash they can be the only trace of the cause.
- A microphone that stops delivering sound is noticed within ten seconds, reported and started again. Before, the speaker stayed deaf to the wake word until a restart, without a word in the log.
- A second program that uses the voice assistant for a while and disconnects no longer leaves the speaker deaf: Home Assistant gets the voice assistant back.
- An update now also renews the hardware watchdog, once it is confirmed. Before, the old version kept running until the next restart.
- The web page opens in a second browser window or on a second device behind the same address. Before, the first window could hold so many connections that the second one stayed empty.
- Music Assistant (Sendspin) and the speaker share one volume: the slider there moves the speaker's volume, and turning the knob or changing it in Home Assistant shows there. Before, it showed 100 % and was a second volume on top. `SENDSPIN_VOLUME="own"` brings that back. If you had turned Music Assistant down, music is louder after the update: set the speaker's volume first.
- Music Assistant (Sendspin): pause in Home Assistant really pauses the music; before, it only went silent and played on. The sleep timer does the same, for all rooms that play together, so music no longer comes back after the next alarm. Title and artist show again.
- Spotify: when the app's slider stood higher than the speaker, one step down could make the speaker very loud. It now follows the slider step by step.
- A music service that is switched off or crashes while playing no longer counts as playing and no longer keeps other music silent.
- Home Assistant: a running timer can be cancelled again (*Cancel timers*).
- Alarms: after an alarm that fades out and has no volume of its own, the speaker stayed at volume 0, so the next alarm could be silent. Snoozing, a second alarm and the sleep timer no longer leave a wrong volume either. Switching off a snoozed alarm in Home Assistant ends it.
- Stopping or snoozing an alarm with a button on the speaker brings the volume from before back; it stayed at the alarm's volume.
- A new highest volume lowers the current volume at once, not only at the next change.
- Sendspin (built-in search for Music Assistant): music no longer loses its first seconds, and setting up a new speaker no longer leaves a second, dead player in Music Assistant.
- The speaker could get a new address from the router after a restart. Its request to register the speaker's name looked like a second device to some routers; now it no longer does.
- Installer: the check at the end no longer reports running music services as missing.
- Installer: finds the speaker again when its address changes, shows how long it waits and for how long at most, shows a generated web password before the last restart, and says clearly at the end when the check found problems. The check no longer reports Sendspin or blocked ports as missing. The Wi-Fi script says when the setup network has moved and the step must be repeated.
- First install: it stopped at "waiting for SSH" on a freshly flashed Invoke. The speaker now restarts once in the middle of the install, which starts SSH. The installer also no longer hangs at the final restart, and its check no longer reports Bluetooth as missing when it is only hidden until you press the Bluetooth button.
- The reset button no longer runs Harman's own reset while Afterparty runs. That reset deleted Afterparty together with all the speaker's data and left plain StockRoot with its open root shell. A short press is now a button like the others and can be mapped to an action.
- UPnP/DLNA and Snapcast no longer have a second volume of their own: their sliders are the speaker's volume and follow the knob. If one of them was turned down, it is louder after the update: set the speaker's volume first.
- AirPlay: the phone's slider moves the volume in steps, so touching it no longer makes the speaker jump.
- After a restart of its software, the speaker still knows what is playing and what was paused, and a volume lowered by an alarm or the sleep timer comes back.
- A snoozed alarm rings again even if another alarm rang in between.
- Home Assistant: no more volume 0 % after a start and no 1970 as last boot, a new speaker name shows at once, and the player no longer stays on "paused" after other music has ended.
- Pausing Bluetooth from Home Assistant and then disconnecting the phone no longer keeps other music silent.
- After an update, a main program that crashes every few minutes now also makes the speaker go back to the previous version.
- Home Assistant's port is no longer reachable over the speaker's open setup network.
- SSH switched off now stays off. Before, it opened again by itself when Afterparty's main program kept failing.

#### Note
- **Music Assistant (Sendspin): the speaker appears there about 3 minutes after this update, once,** if it used the older player before. The new player waits until Music Assistant has let go of the old one, so that it takes its place and keeps its settings.
- **Spotify Connect is off on new installs and after *Erase all settings*.** Spotify blocks the player used here (librespot) for more and more accounts: the app connects, then every track is skipped. Nobody has a fix. If your account still works, switch it on under *System > Services* or in Home Assistant; otherwise play Spotify through AirPlay or Music Assistant. Speakers in use keep their setting.
- **Google Cast is off unless it was switched on in the settings file;** switch it on under *System > Services* or in Home Assistant.
- **Bluetooth uses the SBC codec only.** AAC is left out for license reasons; phones pick SBC by themselves.
- **Updates show up in Home Assistant.** The speaker looks for a new version once a day on this project's release page; `UPDATE_CHECK="off"` in the settings file stops that.
- **Public holidays:** the German holiday list is gone. Alarms that were set to skip public holidays now ring on holidays too; "Skip next" still works.
- **Briefing:** the severe weather warnings and pollen items (German weather service) are removed and drop out of saved briefings by themselves. The German news presets are gone; a saved feed keeps playing and shows as "Other feed".
- **MQTT and the Afterparty integration are gone; connect over ESPHome instead.** In Home Assistant, the speaker shows up by itself under *Settings > Devices & services*: click *Add*. Then remove the old integration and the MQTT device and check automations that used their entities. The Wyoming voice satellite went with them.
- **Voice:** the mode "wake word in Home Assistant" worked only over Wyoming; it becomes "wake word on the speaker".
- **API keys:** on a speaker that was connected over ESPHome, its API keys were switched off; the update removes them once. Create new ones where needed. Speakers that used the integration keep their keys.

### Deutsch

Afterparty setzt nicht mehr Deutschland voraus, und Home Assistant bindet den Lautsprecher nur noch auf einem Weg an: als ESPHome-Gerät. Einige Funktionen, die nur in Deutschland gingen, sind entfernt, ebenso MQTT und die eigene Home-Assistant-Integration von Afterparty; vor dem Update den Hinweis lesen.

#### Neu
- **Home Assistant fügt den Lautsprecher mit einem Klick hinzu.** Es findet ihn von selbst, setzt den Schlüssel und fragt nach dem Raum; keine Adresse, kein Schlüssel, kein Token einzutragen. Der Sprachassistent ist nach dem Hinzufügen an.
- **Home Assistant: Der Schalter *Microphone* heißt jetzt *Mute* und wirkt umgekehrt,** wie bei Home Assistant Voice. Automationen mit `switch.…_microphone` brauchen den neuen Schalter.
- **Aktivierungswort bei Musik:** *Wake word sensitivity* in Home Assistant hat die drei Stufen von Home Assistant Voice, für Hey Jarvis und Okay Nabu. Eine höhere Stufe hört dich leichter und reagiert öfter aus Versehen: auf der höchsten etwa dreimal so oft wie bisher (gemessen für Hey Jarvis). Eigene Aktivierungswörter behalten ihre Schwelle.
- **Musik ist fast stumm, solange der Lautsprecher zuhört und antwortet** (40 dB leiser, bisher 20), damit weniger davon in deiner Frage landet. *Lower music while listening* in Home Assistant ändert das; ein selbst eingestellter Wert bleibt.
- **Spotify findet den Lautsprecher auch in vollen Netzen.** Bei vielen Spotify-Geräten fragen Apps in mehreren Paketen, und die überging librespot; so konnte der Lautsprecher nach einer Minute aus der Liste verschwinden.
- **Der Installer fragt, wie du den Lautsprecher nutzt:** mit Home Assistant (`--ha`: die eigene Weboberfläche bleibt aus, bis du sie in Home Assistant einschaltest) oder für sich (`--solo`: Weboberfläche an, kein Angebot an Home Assistant, Music Assistant aus, bis du es einschaltest). Eine Erstinstallation per Skript braucht eines von beiden; Updates behalten die Wahl.
- **Installieren ohne Docker und Go.** Ist auf deinem Rechner nichts gebaut, nimmt der Installer das veröffentlichte Paket und prüft die Signatur allein mit Python. Tidal Connect braucht weiter einen Bau.
- **Die Weboberfläche lässt sich in Home Assistant ein- und ausschalten** (*Web page*), ohne Neustart. Solange sie mit einem erzeugten Passwort an ist, zeigt Home Assistant es an (*Web page password*); *New web page password* erzeugt ein neues und meldet alle ab.
- **SSH ist nach einer neuen Installation aus.** Der Installer schaltet es am Ende aus; einschalten bei Bedarf in Home Assistant oder, neu, auf der Weboberfläche (*System > Zugang & Protokolle*). Von selbst geht es nie mehr an. Lautsprecher in Gebrauch behalten ihre Einstellung.
- **Mit der Reset-Taste zurück zur vorigen Version:** fünfmal kurz in 10 Sekunden, auch wenn das Hauptprogramm von Afterparty tot ist. Nach dem Einstecken mindestens 3 Minuten warten.
- **Das erste Web-Passwort nach *Alle Einstellungen löschen* braucht einen Tastendruck am Lautsprecher.** SSH-Schlüssel eintragen, SSH einschalten, eine Sicherung einspielen und das Passwort ändern fragen nach dem aktuellen Web-Passwort.
- **Kein „Entity not found“ mehr beim Hinzufügen.** Ein Lautsprecher mit ausgeschaltetem Sprachassistenten erschien erst ohne ihn; Home Assistant fragte dann auf der falschen Seite nach Name und Raum und brach mit Fehlern ab. Jetzt öffnet es gleich die Einrichtung der Sprache. Den Sprachassistenten ein- oder auszuschalten unterbricht die Verbindung nicht mehr.
- **UPnP/DLNA ist bei neuen Installationen aus.** Home Assistant bot denselben Lautsprecher sonst zweimal an. Lautsprecher in Gebrauch behalten ihre Einstellung; der Schalter ist unter *System > Dienste*.
- ESPHome: was gerade läuft (Titel, Interpret), eine Zahl, die einen Timer startet, die Zahl laufender Timer, der Zustand des Weckers, WLAN-Paketverlust, die Zeit des letzten Starts, Knöpfe für Türklingel und Piepton, und die Tasten des Lautsprechers als Ereignis-Entitäten (kurz, doppelt, dreifach, lang) für Automationen.
- Briefing: Wetter in °C oder °F (wer einen Ort in einem Land mit °F wählt, bekommt °F), und die gesprochene Uhrzeit in 12 oder 24 Stunden.
- API-Schlüssel gelten jetzt in jedem Fall, auch während Home Assistant über ESPHome angebunden ist (Skripte, andere Lautsprecher, Prometheus).
- **Alle Einstellungen löschen:** die Reset-Taste etwa 10 Sekunden halten (der Leuchtring wird rot und läuft ab; jede Taste bricht ab) oder unter System > Sicherung & Update, das nach dem Web-Passwort fragt. Gelöscht werden alle Einstellungen, Anmeldungen, Kopplungen und Schlüssel und das WLAN; die installierte Afterparty-Fassung bleibt. Der Lautsprecher startet im Einrichtungsmodus neu. Danach ins WLAN bringen, ein neues Web-Passwort wählen und erneut zu Home Assistant hinzufügen. Home Assistant kann es nicht auslösen.
- **Klang und Wecker auch in Home Assistant:** Bass, Höhen, Loudness, Nachtmodus, Raumkorrektur (sobald gemessen), höchste Lautstärke, Absenkung bei Durchsagen und deren Lautstärke, ob nur die neueste Quelle spielt, Timer auf dem Leuchtring, Wechsel zu einem besseren Access Point und ein Schalter je Wecker.

#### Verbessert
- **Das Protokoll hilft zu sehen, warum der Lautsprecher nicht auf sein Aktivierungswort reagiert hat:** wie nah es dran war, falls überhaupt, und wie laut es am Mikrofon in den letzten zehn Minuten war. Nur Zahlen, nie Ton.
- **Eine Sicherheitsprüfung vor dieser Version, die Funde sind behoben** (was geschützt ist und was nicht, auf Englisch: [SECURITY.md](SECURITY.md)):
  - Nur root kann auf dem Lautsprecher das Mikrofon öffnen. Vorher konnte es jedes Programm dort, auch bei stummem Mikrofon.
  - Bluetooth: Bei geschlossenem Kopplungsfenster kann sich niemand koppeln, auch kein schon einmal gekoppeltes Handy. BlueZ ist jetzt 5.88 und der SSH-Server Dropbear 2026.95, beide mit Sicherheitskorrekturen.
  - Wird der Lautsprecher neu zu Home Assistant hinzugefügt, gilt ein erzeugtes Web-Passwort nicht mehr und die Seite geht aus; beim nächsten Einschalten gibt es ein neues. Ein selbst gesetztes Passwort bleibt.
  - Updates kommen nur noch über die signierte Liste der Versionen, und die Version muss die angebotene sein.
  - Der DNS-Dienst des Herstellers läuft nicht mehr als root, und Programme auf dem Lautsprecher erreichen die offene adb-Shell nicht und sehen keine Kernel-Adressen.
  - *Alle Einstellungen löschen* löscht auch ältere Einstellungen und Schlüssel in der Rücknahme-Kopie. Der Ordner mit den Einstellungen ist für andere Programme zu.
  - Ein böswilliger Kalender kann den Lautsprecher nicht mehr beschäftigen, und ein Briefing geht ohne einen Teil weiter, der zu spät kommt.
  - Das Diagnosepaket lässt auch Namen von Weckern und Timern, die eigene Domain und Schlüssel in Senderadressen weg.
- **Die Deinstallation löscht Einstellungen, Passwörter und Kopplungen.** `--keep` lässt sie stehen; das offene System zeigt sie dann jedem im Netz.
- **Automatische Updates nachts gehen Weckern und Timern aus dem Weg.** Keines beginnt, während ein Timer läuft oder in den 30 Minuten vor einem Wecker samt Sonnenaufgangslicht, auch wenn er erst beim Laden gestellt wurde; es folgt später in derselben Nacht.
- **Ein Update wird nicht mehr wegen eines Dienstes zurückgenommen, der schon vorher aus war oder ausfiel.** Ein Update, das nicht beginnen konnte, sagt das und lässt sich noch einmal versuchen.
- Kalender aus Outlook und Exchange werden in jeder Windows-Zeitzone zur richtigen Zeit gelesen; bisher kannte der Lautsprecher nur neun europäische und nordamerikanische Zonen.
- Die Sendersuche bietet jedes Land an, ohne Vorauswahl.
- Updates: Startet die neue Version nach einem Update gar nicht, kehrt der Lautsprecher jetzt von selbst zur vorigen zurück. Bisher tat er das nur, wenn ein Dienst wiederholt ausfiel. Die zehn Minuten, in denen er eine neue Version beobachtet, zählen jetzt nur, solange der Lautsprecher läuft.
- Zwei Lautsprecher in einem Netz teilen sich keinen Namen mehr. Harmans System nennt jeden „podium“, deshalb konnten Home Assistant, Spotify, AirPlay und die Liste der anderen Lautsprecher den falschen erreichen. Jeder kündigt jetzt seinen eigenen Namen an, wartet damit auf das WLAN und folgt einer geänderten Adresse; die letzten beiden Punkte gelten auch für Chromecast.
- Neue Installationen beginnen neutral: Zeitzone UTC (das Installationsprogramm übernimmt weiter die Zone des Rechners), ein englisches Briefing, internationale Standardsender und der Nachrichten-Podcast der BBC.
- **Programme, die Medien aus dem Netz abspielen, haben keine vollen Systemrechte mehr:** Radio, Podcasts, Weck-Streams, Ansagen, hochgeladene Klänge, Google Cast, UPnP/DLNA, Music Assistant (Sendspin), Spotify, AirPlay und Snapcast. Eine Lücke in einem davon öffnet nicht mehr den ganzen Lautsprecher. Kopplungen, die Spotify-Anmeldung und der Player in Music Assistant bleiben. Geht der Ton an einen Bluetooth-Lautsprecher, laufen sie weiter mit vollen Rechten.

#### Behoben
- *New web page password* in Home Assistant tat kommentarlos nichts, solange die Weboberfläche noch nie an war. Der Knopf schaltet sie jetzt ein und zeigt sofort das neue Passwort; ein Tastendruck am Lautsprecher ist nicht mehr nötig.
- Eine Durchsage während eines Gesprächs mit dem Sprachassistenten stellte die Musik vor dessen Ende wieder auf volle Lautstärke.
- **Viele halb offene Verbindungen blockieren den Anschluss von Home Assistant nicht mehr.** Wer den Schlüssel des Lautsprechers nicht gezeigt hat, bekommt nur wenige Plätze; Verbindungen von Home Assistant werden dafür nie getrennt.
- **Zwei Handys per Bluetooth:** Die Lautstärke bleibt bei einem Handy, das andere übernimmt mit dem ersten Druck auf seine Lautstärketasten, ohne Sprung in der Lautstärke. Bisher konnte der Lautsprecher ständig zwischen beiden wechseln.
- Anmeldung: Bei einer Flut falscher Passwörter werden Versuche über eine kurze Warteschlange hinaus sofort abgewiesen und zählen nicht gegen dich. Höchstens 64 Browser bleiben angemeldet.
- Weboberfläche: Sie lädt von selbst, sobald der Lautsprecher wieder antwortet; am Handy verdeckt ein Hinweis *Speichern* nicht mehr; dieselbe Sicherung lässt sich nach einem falschen Passwort erneut wählen; eine Klangänderung kurz vor dem Verlassen der Seite bleibt erhalten; *Rückgängig* verschwindet, wenn es nichts mehr bewirken kann; mehr geht mit Tastatur und Bildschirmleser.
- Google Cast: Ein hängender Player wird endgültig beendet.
- **Ein abgestürzter Musikdienst ist sofort wieder da,** nicht erst nach bis zu 30 Sekunden. Ein eigenes kleines Programm startet und überwacht jetzt die Dienste.
- **Der Lautsprecher tut im Hintergrund viel weniger.** Bisher startete er alle 30 Sekunden über hundert kleine Programme, nur um festzustellen, dass sich nichts geändert hat. Jetzt sieht ein kleines, ständig laufendes Programm nach, ohne eines zu starten, und handelt nur bei einer Änderung. Eine entfernte Firewall-Regel fällt nach etwa 10 Sekunden auf, von Hand über SSH gespeicherte Einstellungen ebenso.
- Die Prüfung im Hintergrund alle 30 Sekunden startet viel weniger Programme. Sie konnte den Lautsprecher mehrere Sekunden lang bremsen.
- Ein hängendes Hauptprogramm wird jetzt wirklich beendet und neu gestartet. Bisher stand es nur im Protokoll, und der Lautsprecher lief ohne es weiter.
- Die Home-Assistant-Option „Subscribe to logs from the device“ funktioniert: Das Protokoll des Lautsprechers erscheint in dem von Home Assistant, ohne Passwörter, Schlüssel und Namen. Ungewöhnliche Meldungen des Linux-Kernels sind als Warnungen dabei; nach einem Absturz können sie die einzige Spur der Ursache sein.
- Liefert das Mikrofon keinen Ton mehr, fällt das binnen zehn Sekunden auf, wird gemeldet und die Aufnahme neu gestartet. Bisher blieb der Lautsprecher bis zu einem Neustart taub für das Aktivierungswort, ohne ein Wort im Protokoll.
- Nutzt ein zweites Programm den Sprachassistenten eine Weile und trennt sich wieder, bleibt der Lautsprecher nicht mehr taub: Home Assistant bekommt den Sprachassistenten zurück.
- Ein von Hand ohne Rücknahme-Kopie eingespieltes Update, das mittendrin scheitert, sagt das und hinterlässt keine Sperre mehr. Andere Programme auf dem Lautsprecher können Updates nicht mehr blockieren, indem sie den Platz der Sperre belegen.
- Snapcast: Fehlgeschlagene Starts hinterlassen nicht mehr immer mehr wartende Programme.
- Installer: Ein Benutzerordner mit Leerzeichen im Pfad und ein Name des Lautsprechers mit `/` oder `&` funktionieren; die letzte Prüfung nimmt den eigenen Port der Weboberfläche.
- Music Assistant (Sendspin): auf jedem Lautsprecher derselbe neue Player, mit Verschlüsselung und einem Drittel des Speicherbedarfs, statt zweier verschiedener. Er findet Music Assistant von selbst. Bisher nutzten Lautsprecher ohne eingetragenen Server einen älteren Player, der beim Senderwechsel Ton verlor.
- Music Assistant (Sendspin) und der Lautsprecher haben eine gemeinsame Lautstärke: Der Regler dort stellt die des Lautsprechers, und was am Drehrad oder in Home Assistant geändert wird, erscheint dort. Bisher zeigte er 100 % und war eine zweite Lautstärke obendrauf. `SENDSPIN_VOLUME="own"` bringt das zurück. Wer Music Assistant leiser gestellt hatte, hört Musik nach dem Update lauter: vorher die Lautstärke des Lautsprechers einstellen.
- Music Assistant (Sendspin): Pause in Home Assistant hält die Musik wirklich an; bisher wurde sie nur stumm und lief weiter. Der Schlummertimer ebenso, für alle Räume, die zusammen spielen; so kommt Musik nicht mehr nach dem nächsten Wecker zurück. Titel und Interpret erscheinen wieder.
- Spotify: Stand der Regler der App höher als der Lautsprecher, konnte ein Schritt nach unten ihn sehr laut machen. Er folgt dem Regler jetzt schrittweise.
- Ein Musikdienst, der beim Spielen ausgeschaltet wird oder abstürzt, gilt nicht mehr als spielend und hält andere Musik nicht mehr stumm.
- Home Assistant: Ein laufender Timer lässt sich wieder abbrechen (*Cancel timers*).
- Wecker: Nach einem Wecker mit Ausblenden und ohne eigene Lautstärke blieb der Lautsprecher auf Lautstärke 0, der nächste Wecker konnte also stumm sein. Auch Schlummern, ein zweiter Wecker und der Schlummertimer hinterlassen keine falsche Lautstärke mehr. Wer einen schlummernden Wecker in Home Assistant ausschaltet, beendet ihn damit.
- Wer einen Wecker mit einer Taste am Lautsprecher stoppt oder schlummern lässt, bekommt die Lautstärke von vorher zurück; bisher blieb die des Weckers.
- Eine neue höchste Lautstärke senkt die jetzige sofort, nicht erst bei der nächsten Änderung.
- Sendspin (mit eigener Suche nach Music Assistant): Musik verliert die ersten Sekunden nicht mehr, und das Einrichten eines neuen Lautsprechers hinterlässt keinen zweiten, toten Player in Music Assistant.
- Der Lautsprecher konnte nach einem Neustart vom Router eine neue Adresse bekommen. Die Anfrage, die seinen Namen anmeldet, sah für manche Router wie ein zweites Gerät aus; das ist behoben.
- Installer: Die Prüfung am Ende meldet laufende Musikdienste nicht mehr als fehlend.
- Installer: Er findet den Lautsprecher wieder, wenn sich dessen Adresse ändert, zeigt, wie lange er wartet und wie lange höchstens, nennt ein erzeugtes Web-Passwort schon vor dem letzten Neustart und sagt am Ende deutlich, wenn die Prüfung Probleme gefunden hat. Die Prüfung meldet Sendspin und gesperrte Ports nicht mehr als fehlend. Das WLAN-Skript sagt, wenn das Einrichtungsnetz umgezogen ist und der Schritt wiederholt werden muss.
- Erstinstallation: Auf einem frisch geflashten Invoke blieb sie bei „warte auf SSH“ stehen. Der Lautsprecher startet jetzt mitten in der Installation einmal neu und damit SSH. Der Installer hängt auch nicht mehr beim letzten Neustart, und seine Prüfung meldet Bluetooth nicht mehr als fehlend, wenn es nur bis zum Druck auf den Bluetooth-Knopf unsichtbar ist.
- Die Reset-Taste startet nicht mehr Harmans eigenes Zurücksetzen, solange Afterparty läuft. Das löschte Afterparty samt allen Daten des Lautsprechers und hinterließ ein nacktes StockRoot mit offener Root-Shell. Ein kurzer Druck ist jetzt eine Taste wie die anderen und lässt sich mit einer Aktion belegen.
- UPnP/DLNA und Snapcast haben keine zweite, eigene Lautstärke mehr: Ihre Regler stellen die des Lautsprechers und folgen dem Drehrad. War einer davon leiser gestellt, ist er nach dem Update lauter: zuerst die Lautstärke des Lautsprechers einstellen.
- AirPlay: Der Regler des Handys bewegt die Lautstärke schrittweise; ihn anzufassen lässt den Lautsprecher nicht mehr springen.
- Nach einem Neustart seiner Software weiß der Lautsprecher noch, was spielt und was angehalten war, und eine von Wecker oder Schlummertimer gesenkte Lautstärke kommt zurück.
- Ein schlummernder Wecker klingelt auch dann wieder, wenn dazwischen ein anderer geklingelt hat.
- Home Assistant: nach dem Start keine Lautstärke 0 % und kein letzter Start im Jahr 1970 mehr, ein neuer Name erscheint sofort, und der Player bleibt nicht mehr auf „pausiert“, wenn andere Musik zu Ende ist.
- Bluetooth in Home Assistant anhalten und dann das Handy trennen hält andere Musik nicht mehr stumm.
- Stürzt das Hauptprogramm nach einem Update alle paar Minuten ab, kehrt der Lautsprecher jetzt auch dann zur vorigen Version zurück.
- Der Port für Home Assistant ist über das offene Einrichtungsnetz des Lautsprechers nicht mehr erreichbar.
- Ausgeschaltetes SSH bleibt jetzt aus. Bisher ging es von selbst wieder auf, wenn das Hauptprogramm von Afterparty immer wieder scheiterte.

#### Hinweis
- **Music Assistant (Sendspin): Der Lautsprecher erscheint dort nach diesem Update einmalig erst nach gut 3 Minuten,** wenn er bisher den älteren Player nutzte. Der neue Player wartet, bis Music Assistant den alten losgelassen hat; so tritt er an dessen Stelle und behält die Einstellungen.
- **Spotify Connect ist nach einer Neuinstallation und nach *Alle Einstellungen löschen* aus.** Spotify sperrt den Player, den Afterparty nutzt (librespot), für immer mehr Konten: Die App verbindet sich, dann wird jeder Titel übersprungen. Eine Lösung gibt es nicht. Geht dein Konto noch, schalte es unter *System > Dienste* oder in Home Assistant ein; sonst spiel Spotify über AirPlay oder Music Assistant. Lautsprecher in Gebrauch behalten ihre Einstellung.
- **Google Cast ist aus, wenn es in der Einstellungsdatei nicht eingeschaltet war;** einschalten unter *System > Dienste* oder in Home Assistant.
- **Bluetooth nutzt nur noch den Codec SBC.** AAC fehlt aus Lizenzgründen; Telefone wählen SBC von selbst.
- **Updates erscheinen in Home Assistant.** Der Lautsprecher sucht einmal am Tag auf der Release-Seite dieses Projekts nach einer neuen Version; `UPDATE_CHECK="off"` in der Einstellungsdatei schaltet das ab.
- **Feiertage:** Die deutsche Feiertagsliste ist entfernt. Wecker, die an Feiertagen aussetzen sollten, klingeln jetzt auch an Feiertagen; „Nächstes Mal aussetzen“ geht weiter.
- **Briefing:** Die Bausteine Unwetterwarnungen und Pollenflug (Deutscher Wetterdienst) sind entfernt und fallen aus gespeicherten Briefings von selbst heraus. Die deutschen Nachrichten-Vorgaben sind weg; ein gespeicherter Feed spielt weiter und erscheint als „Anderer Feed“.
- **MQTT und die Afterparty-Integration sind entfernt; stattdessen über ESPHome anbinden.** In Home Assistant erscheint der Lautsprecher von selbst unter *Einstellungen > Geräte & Dienste*: auf *Hinzufügen* klicken. Danach die alte Integration und das MQTT-Gerät entfernen und Automationen prüfen, die deren Entitäten nutzten. Der Wyoming-Sprachsatellit ist mit entfernt.
- **Sprache:** Der Modus „Aktivierungswort in Home Assistant“ ging nur über Wyoming; er wird zu „Aktivierungswort auf dem Lautsprecher“.
- **API-Schlüssel:** Auf einem Lautsprecher, der über ESPHome angebunden war, waren seine API-Schlüssel aus; das Update entfernt sie einmal. Bei Bedarf neue anlegen. Lautsprecher, die die Integration nutzten, behalten ihre Schlüssel.

## [1.0.4] — 2026-12-06

### English

The speaker keeps its volume when a phone reconnects over Bluetooth, subscribed calendars can no longer slow it down or fill its memory, and AirPlay runs on the current Shairport Sync.

#### Improved
- AirPlay: the receiver is now Shairport Sync 5.6.3 instead of 4.3.7, the maintained line with current fixes. Still AirPlay 1, no change to settings.

#### Fixed
- Bluetooth volume: when a phone connected or reconnected, the speaker could take over the phone's old volume. The phone reports its own value right after connecting, and that counted as a change made at the phone; a quick reconnect was not noticed at all. Leuchtfeuer now notices every connect at once and gives the phone the speaker's volume. A change at the phone in the first two seconds after connecting is set back.
- Calendar: a subscribed calendar with a repeat rule that lists the same month or weekday many times could fill the memory and take seconds per briefing. Repeated entries now count once.
- Calendar: many monthly or yearly series that began long ago made the briefing slow. They are now skipped in one step.
- Calendar: daily and weekly events at a time that does not exist on the day summer time begins (for instance 02:30) moved one hour later for some weeks after the switch. They now stay at their time.

All changes: https://github.com/shrippen/leuchtfeuer/compare/v1.0.3...v1.0.4

### Deutsch

Der Lautsprecher behält seine Lautstärke, wenn sich ein Handy über Bluetooth neu verbindet, abonnierte Kalender können ihn nicht mehr ausbremsen oder seinen Speicher füllen, und AirPlay läuft mit dem aktuellen Shairport Sync.

#### Verbessert
- AirPlay: Der Empfänger ist jetzt Shairport Sync 5.6.3 statt 4.3.7, die gepflegte Linie mit aktuellen Korrekturen. Weiter AirPlay 1, an den Einstellungen ändert sich nichts.

#### Behoben
- Bluetooth-Lautstärke: Verband sich ein Handy oder verband es sich neu, konnte der Lautsprecher dessen alte Lautstärke übernehmen. Das Handy meldet gleich nach dem Verbinden seinen eigenen Wert, und der galt als Änderung am Handy; ein schnelles Neuverbinden wurde gar nicht bemerkt. Leuchtfeuer bemerkt jetzt jedes Verbinden sofort und gibt dem Handy die Lautstärke des Lautsprechers. Eine Änderung am Handy in den ersten zwei Sekunden nach dem Verbinden wird zurückgestellt.
- Kalender: Ein abonnierter Kalender mit einer Wiederholungsregel, die denselben Monat oder Wochentag vielfach nennt, konnte den Speicher füllen und je Briefing Sekunden kosten. Wiederholte Einträge zählen jetzt einmal.
- Kalender: Viele monatliche oder jährliche Serien, die vor langer Zeit begannen, machten das Briefing langsam. Sie werden jetzt in einem Schritt übersprungen.
- Kalender: Tägliche und wöchentliche Termine zu einer Uhrzeit, die es am Tag der Umstellung auf Sommerzeit nicht gibt (etwa 02:30), rutschten danach einige Wochen lang eine Stunde später. Sie bleiben jetzt bei ihrer Uhrzeit.

## [1.0.3] — 2026-12-06

### English

AirPlay on the Invoke now works with iPhone, iPad and Mac, and the volume stays where you set it, over Bluetooth and on the Invoke. Speakers on 1.0.2 need one update by hand (see Note).

#### Improved
- The Home Assistant integration links its documentation and issue tracker to the public project page and GitHub; web radio search and the voice satellite name GitHub as the project address.
- Briefing and room measurement now appear among the playing sources: in the web interface, in Home Assistant and in the metrics.
- HTTPS settings: the fields of a DNS provider come first, its secret (token, password) after them.
- A setting that cannot be saved is now written to the log instead of being lost silently.
- Cast sets the volume only through Leuchtfeuer, like Bluetooth; if the service is not reachable, it logs an error instead of changing the mixer itself.
- The web interface uses the current Kante design; a paired but disconnected device shows “–”.

#### Fixed
- Bluetooth volume: several quick volume steps on the phone could make the volume jump back and forth between a few levels without end. The speaker's late confirmations went back to the phone as new changes. Leuchtfeuer now recognises its own values for two seconds, and after two quiet seconds it brings the phone to the speaker's volume, so the speaker always has the final say.
- Invoke volume: quick changes (knob, phone, Home Assistant) could overshoot or jump back. The speaker read its volume with a command that itself changed it, and two changes could run at once. It now reads without changing and runs one change at a time. Found and fixed by Eddy Zhiqiang Ji.
- AirPlay on the Invoke: iPhone, iPad and Mac broke off the connection before playing. The receiver answered Apple's sign-in challenge with an encryption instead of a signature. Found and fixed by Eddy Zhiqiang Ji.
- AirPlay fell silent after a second when the phone was also connected over Bluetooth: its player status counted as Bluetooth playback. Now only sound that really arrives over Bluetooth counts. Found and fixed by Eddy Zhiqiang Ji.
- Update from the web interface: it refused Leuchtfeuer's own release packages.
- Security: a signed update package could delete settings, keys and files outside the program folder. Only program files may now be removed.
- Calendar: a subscribed calendar could crash Leuchtfeuer or keep it busy for minutes, for instance during the briefing: with a short or out-of-range weekday in a repeat rule, with very many continued lines, or with many old daily or weekly series. Further such cases follow in a later release.

#### Note
- Speakers on 1.0.2 cannot install this update from the web interface (the bug fixed above). Update once by hand: on the Invoke with `./install.sh --prebuilt`, on other Linux by running `setup.sh` from the new package. With Tidal Connect on the Invoke, build and run `./install.sh` without `--prebuilt` instead: the release package has no Tidal, and `--prebuilt` removes it. Settings, keys and pairings stay; later updates work from the web interface again.

All changes: https://github.com/shrippen/leuchtfeuer/compare/v1.0.2...v1.0.3

### Deutsch

AirPlay am Invoke geht jetzt mit iPhone, iPad und Mac, und die Lautstärke bleibt, wo man sie einstellt, über Bluetooth und am Invoke. Lautsprecher mit 1.0.2 brauchen ein Update von Hand (siehe Hinweis).

#### Verbessert
- Die Home-Assistant-Integration verweist für Dokumentation und Fehlermeldungen auf die öffentliche Projektseite und GitHub; Webradio-Suche und Sprachsatellit nennen GitHub als Projektadresse.
- Briefing und Raumeinmessung erscheinen jetzt unter den spielenden Quellen: in der Weboberfläche, in Home Assistant und in den Metriken.
- HTTPS-Einstellungen: Die Felder eines DNS-Anbieters stehen zuerst, sein Geheimnis (Token, Passwort) danach.
- Eine Einstellung, die sich nicht speichern lässt, steht jetzt im Protokoll, statt still verloren zu gehen.
- Cast stellt die Lautstärke nur über Leuchtfeuer, wie Bluetooth; ist der Dienst nicht erreichbar, protokolliert es einen Fehler, statt den Regler selbst zu verstellen.
- Die Weboberfläche nutzt das aktuelle Kante-Design; ein gekoppeltes, nicht verbundenes Gerät zeigt „–“.

#### Behoben
- Bluetooth-Lautstärke: Mehrere schnelle Lautstärkestufen am Handy konnten die Lautstärke endlos zwischen einigen Werten hin und her springen lassen. Die verspäteten Bestätigungen des Lautsprechers gingen als neue Änderung ans Handy zurück. Leuchtfeuer erkennt seine eigenen Werte jetzt zwei Sekunden lang, und nach zwei ruhigen Sekunden bringt es das Handy auf die Lautstärke des Lautsprechers; der Lautsprecher hat immer das letzte Wort.
- Invoke-Lautstärke: Schnelle Änderungen (Drehknopf, Handy, Home Assistant) konnten überschießen oder zurückspringen. Der Lautsprecher las seine Lautstärke mit einem Befehl, der sie selbst änderte, und zwei Änderungen konnten gleichzeitig laufen. Jetzt liest er, ohne zu ändern, und führt eine Änderung nach der anderen aus. Gefunden und behoben von Eddy Zhiqiang Ji.
- AirPlay am Invoke: iPhone, iPad und Mac brachen die Verbindung vor der Wiedergabe ab. Der Empfänger beantwortete Apples Anmeldeprüfung mit einer Verschlüsselung statt einer Signatur. Gefunden und behoben von Eddy Zhiqiang Ji.
- AirPlay verstummte nach einer Sekunde, wenn das Handy auch über Bluetooth verbunden war: Sein Player-Status galt als Bluetooth-Wiedergabe. Jetzt zählt nur Ton, der wirklich über Bluetooth ankommt. Gefunden und behoben von Eddy Zhiqiang Ji.
- Update aus der Weboberfläche: Es lehnte die eigenen Release-Pakete von Leuchtfeuer ab.
- Sicherheit: Ein signiertes Update-Paket konnte Einstellungen, Schlüssel und Dateien außerhalb des Programmordners löschen. Jetzt dürfen nur Programmdateien entfernt werden.
- Kalender: Ein abonnierter Kalender konnte Leuchtfeuer abstürzen lassen oder minutenlang beschäftigen, etwa beim Briefing: mit einem zu kurzen oder ungültigen Wochentag in einer Wiederholungsregel, mit sehr vielen Folgezeilen oder mit vielen alten täglichen oder wöchentlichen Serien. Weitere solche Fälle folgen in einem späteren Release.

#### Hinweis
- Lautsprecher mit 1.0.2 können dieses Update nicht aus der Weboberfläche einspielen (der oben behobene Fehler). Einmal von Hand aktualisieren: am Invoke mit `./install.sh --prebuilt`, auf anderem Linux mit `setup.sh` aus dem neuen Paket. Mit Tidal Connect am Invoke stattdessen selbst bauen und `./install.sh` ohne `--prebuilt` ausführen: Das Release-Paket enthält kein Tidal, und `--prebuilt` entfernt es. Einstellungen, Schlüssel und Kopplungen bleiben; spätere Updates gehen wieder aus der Weboberfläche.

## [1.0.2] — 2026-10-10

### English

The first published release of Leuchtfeuer 1.0: any small computer with a speaker, or the abandoned Harman Kardon Invoke, becomes a smart speaker without a cloud. Packages are signed and come from GitHub.

#### New
- Receivers: Spotify Connect, AirPlay, UPnP/DLNA, Cast, Sendspin (Music Assistant), Snapcast multiroom and Bluetooth, through one audio chain into the built-in sound card, HDMI, USB or a Bluetooth speaker.
- At home: a morning briefing with weather, appointments and news, alarms with a backup tone, web radio with station search, room correction measured with your phone, and a setup assistant for the first steps.
- Home Assistant: the speaker registers itself over MQTT, and a custom integration adds a media player with volume, radio, timers, alarms, now playing and announcements over the music.
- Any Linux with systemd and ALSA (Raspberry Pi, mini PC) from one package and `setup.sh`; the Harman Kardon Invoke with its knob, buttons, light ring and microphones.
- A password-protected web interface, a firewall that opens only switched-on services, API keys, Prometheus metrics and a hardware watchdog.
- Signed packages: every package has an Ed25519 signature (`.sig`) next to its checksum (`.sha256`). Updates from the web interface and `install.sh --prebuilt` check it against the key in `docs/release-key.pub` and refuse foreign or altered packages; a failed update rolls back by itself.

#### Improved
- Packages come from GitHub: the release files (`invoke`, `generic-amd64`, `generic-arm64`, `generic-armv7`) are attached to the GitHub releases (https://github.com/shrippen/leuchtfeuer/releases), and `install.sh --prebuilt` and the update from the web interface load them from there.

#### Note
- The tags `v1.0.0` and `v1.0.1` have no release; their builds failed on the runner back then. 1.0.2 contains their state.
- On the Harman Kardon Invoke the installation flashes the speaker, which can brick it: back up the NAND first, as its guide describes.

### Deutsch

Das erste veröffentlichte Release von Leuchtfeuer 1.0: Jeder kleine Rechner mit Lautsprecher, oder der aufgegebene Harman Kardon Invoke, wird ein Smartspeaker ohne Cloud. Die Pakete sind signiert und kommen von GitHub.

#### Neu
- Empfänger: Spotify Connect, AirPlay, UPnP/DLNA, Cast, Sendspin (Music Assistant), Snapcast-Multiroom und Bluetooth, über eine Audiokette in die eingebaute Soundkarte, HDMI, USB oder einen Bluetooth-Lautsprecher.
- Zu Hause: ein Morgen-Briefing mit Wetter, Terminen und Nachrichten, Wecker mit Ersatzton, Webradio mit Sendersuche, eine mit dem Handy gemessene Raumkorrektur und ein Einrichtungsassistent für die ersten Schritte.
- Home Assistant: Der Lautsprecher meldet sich per MQTT an, und eine eigene Integration bringt einen Mediaplayer mit Lautstärke, Radio, Timern, Weckern, aktuellem Titel und Durchsagen über der Musik.
- Jedes Linux mit systemd und ALSA (Raspberry Pi, Mini-PC) aus einem Paket und `setup.sh`; der Harman Kardon Invoke mit Drehknopf, Tasten, Lichtring und Mikrofonen.
- Eine passwortgeschützte Weboberfläche, eine Firewall, die nur eingeschaltete Dienste öffnet, API-Schlüssel, Prometheus-Metriken und ein Hardware-Watchdog.
- Signierte Pakete: Jedes Paket hat eine Ed25519-Signatur (`.sig`) neben der Prüfsumme (`.sha256`). Updates aus der Weboberfläche und `install.sh --prebuilt` prüfen sie gegen den Schlüssel in `docs/release-key.pub` und lehnen fremde oder veränderte Pakete ab; ein gescheitertes Update rollt sich selbst zurück.

#### Verbessert
- Pakete kommen von GitHub: Die Release-Dateien (`invoke`, `generic-amd64`, `generic-arm64`, `generic-armv7`) hängen an den GitHub-Releases (https://github.com/shrippen/leuchtfeuer/releases), und `install.sh --prebuilt` und das Update aus der Weboberfläche laden sie von dort.

#### Hinweis
- Die Tags `v1.0.0` und `v1.0.1` haben kein Release; ihre Builds sind damals im Runner gescheitert. 1.0.2 enthält deren Stand.
- Auf dem Harman Kardon Invoke flasht die Installation den Lautsprecher, was ihn unbrauchbar machen kann: zuerst den NAND sichern, wie es seine Anleitung beschreibt.

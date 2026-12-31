# Security

## Report a problem

Please report security problems [privately on GitHub](https://github.com/framefilter/afterparty/security/advisories/new), not
in a public issue. Say what someone could do, from where (same network, Bluetooth range, a web page), and how to see it.
Please leave out passwords, keys and backups.

This is a spare-time project: expect an answer in days, not hours. Fixes go into the newest version only, first as a beta,
then as a finished release. Older versions get none, so please update.

## What protects the speaker

- Home Assistant sets an encryption key when it adds the speaker. After that nothing else is let in on that way.
- The web page needs a password. SSH takes keys only and is off after a
  new install. The open root shell of the original software (adb) is closed.
- A firewall lets in only the ports of what is switched on.
- Updates are signed. The speaker refuses anything that is not signed with the project's key, and older versions.
- Programs that play media from the network run without full rights, with two exceptions (below).
- Bluetooth pairing works only in the five minutes after a press on the Bluetooth button, or after you open it on the web
  page or in Home Assistant.

## What it does not protect against

- **The system underneath is from 2018 and gets no fixes,** with a kernel from 2013. Known holes in it stay, among them in
  Bluetooth ("BlueBorne", within radio range, no pairing needed). With Bluetooth switched off in Afterparty, its radio is
  off as well. Keep the speaker on a network you trust, and never open it to the internet.
- **A program that got onto the speaker is hard to contain.** The limited rights above are a hurdle, not a wall: on a kernel
  this old there are ways around them.
- **Two cases where players still run with full rights:** while music goes out to a Bluetooth speaker, and Tidal Connect (only
  there if you built it in yourself).
- **Whoever is first adds it.** Until a new speaker is in Home Assistant, anyone on your network can add it. If you use it
  without Home Assistant, install it with `--solo`: then nobody can.
- **The web password gives full control,** including updates, SSH keys and backups with every key in them. Without HTTPS it
  crosses your network unencrypted.
- **Anyone on your network can play something,** as with most network speakers.
- ***Mute* is done by software.** The microphone is off for Afterparty and the red light shows it, but no switch cuts the
  wire. If you press the mute button to snooze or end an alarm
  or a timer, that press also switches the microphone, so it can turn it back on.
- **Logs sent to a syslog server travel unencrypted** and include the text of announcements.
- **You cannot yet check the package byte for byte against the source.** The signature shows that it comes from this project,
  not that it matches the code. If that matters to you, build it yourself: [docs/BUILDING.md](docs/BUILDING.md).

## What it connects to on the internet

Nothing is sent to this project, and there are no usage statistics.

| What for | Where to | When |
|---|---|---|
| Updates | github.com | about once a day; can be switched off |
| Clock | the time servers of Harman's software, or `pool.ntp.org` | regularly |
| Names of servers (DNS) | your router; if it does not answer, Google (8.8.8.8), as set by Harman | whenever a name is looked up |
| Radio, podcasts, Cast | the address you choose | while it plays |
| Station search | radio-browser.info | when you search |
| Briefing | open-meteo.com (weather, places), your calendar and news addresses, bbc.co.uk for the preset news podcast | when a briefing runs or you set it up |
| Wake word models | github.com | when you add one |
| Spotify, Tidal | their own servers | while switched on; Spotify is off by default |
| HTTPS with your own domain | Let's Encrypt, your DNS provider, public DNS servers | only if you set it up |

Harman's own software on the speaker is not ours. Its update servers are blocked, and Cortana, its updater and its crash
reports are not started.

# Building Afterparty yourself

For developers. To put Afterparty on an Invoke, use the [Afterparty flasher](https://github.com/framefilter/afterparty-flasher);
it needs none of this. Every step in detail: [INVOKE.md](INVOKE.md).

## Build

You need a Linux PC with `adb`, `docker`, `go` (1.26 or newer), `curl`, `git`, `file`, `python3` and `ssh`. The first build
takes 20 to 60 minutes.

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty
./build.sh --no-tidal
```

`--no-tidal` leaves out Tidal Connect, which is not licensed for this speaker.

## Wi-Fi

A speaker that is not on a Wi-Fi opens the unencrypted network `HK Invoke_XXXXXX`. Connect the PC to it and run:

```sh
scripts/wifi-setup.sh "<your SSID>" --pass-file FILE    # passphrase from the first line of FILE
```

If the speaker asks for a touch, touch its top. Then put the PC back on your network and find the speaker's address in your
router.

## Install

The speaker must already run StockRoot, and `adb connect <speaker-ip>:5555 && adb shell id` must print `uid=0(root)`. Flashing
is not part of this project.

```sh
./install.sh
```

The installer asks for the speaker's address, your SSH key and whether you use it with Home Assistant or on its own (`--ha`
or `--solo` in scripts), and shows what it will do first. `./install.sh --package FILE` installs a signed package instead of
your own build (its `.sig` next to it).

## Update over SSH

SSH must be on: the switch *SSH* in Home Assistant, or *System > Access & logs* on the web page. A signed package from the
[releases page](https://github.com/framefilter/afterparty/releases), with its `.sig` next to it, for one or more speakers:

```sh
scripts/rollout.sh --package FILE --key ~/.ssh/id_ed25519.pub <speaker-ip>
```

Your own build:

```sh
git pull && ./build.sh --no-tidal && ./install.sh --ip <speaker-ip> --key ~/.ssh/id_ed25519.pub
```

Only changed files are sent, and the speaker keeps its settings.

"""Prüft den Lautsprecher im ESPHome-Modus mit aioesphomeapi, so wie Home Assistant ihn anspricht.

Aufruf (vom Go-Test TestESPHomeWithAioesphomeapi): python device_client.py <host> <port> <Schlüssel base64> <Antwort-URL>
Das Mikrofon des Tests liefert nach 2 s "Hey Jarvis". Ausgabe: eine Zeile je Prüfung; Rückgabewert 0, wenn alles stimmt.
"""

import asyncio
import sys

from aioesphomeapi import (
    APIClient,
    EventInfo,
    LightInfo,
    MediaPlayerInfo,
    MediaPlayerState,
    SelectInfo,
    SwitchInfo,
    VoiceAssistantEventType,
    VoiceAssistantFeature,
)
from aioesphomeapi.model import APIVersion, SendspinFeature, SendspinPairingTokenStatus, UpdateCommand, UpdateInfo


def check_updates(cli: APIClient, by_id: dict, states: dict, check) -> None:
    """Update-Entitäten (esphome_update.go): Firmware, Kanal, Automatik (Vorgabe aus), Befehl Prüfen."""
    fw = by_id.get("firmware")
    check("Update-Entität Firmware", isinstance(fw, UpdateInfo) and fw.device_class == "firmware", fw)
    ch = by_id.get("update_channel")
    check("Update-Kanal", isinstance(ch, SelectInfo) and ch.options == ["stable", "beta"], ch)
    auto = by_id.get("install_updates_automatically")
    check("Automatisch installieren", isinstance(auto, SwitchInfo), auto)
    if not isinstance(fw, UpdateInfo) or auto is None:
        return
    st = states.get(fw.key)
    check("Zustand Firmware", st is not None and st.current_version != "" and st.latest_version == st.current_version
          and "channel" in st.title, st)
    cli.update_command(fw.key, UpdateCommand.CHECK)
    check("Automatik Vorgabe aus", auto.key in states and states[auto.key].state is False, states.get(auto.key))


def voice_config_ok(cfg, check):
    """Aktivierungswörter: Hey Jarvis zuerst und aktiv, zwei Plätze wie in Home Assistant."""
    check("Aktivierungswörter", [w.wake_word for w in cfg.available_wake_words][:1] == ["Hey Jarvis"]
          and cfg.active_wake_words == ["hey_jarvis"] and cfg.max_active_wake_words == 2, cfg)


async def check_timer_list(cli: APIClient, check) -> None:
    """Abgleich der Timer nach einer Trennung (esphome_timers.go): das Gerät abonniert seine Timer-Liste, wie Home
    Assistant es beim Verbinden anbietet (subscribe_home_assistant_states_and_services), und nimmt ihren Zustand an."""
    subs = []
    cli.subscribe_home_assistant_states(lambda entity_id, attribute: subs.append((entity_id, attribute)))
    await asyncio.sleep(0.3)
    check("Timer-Liste abonniert", any(e.startswith("timer_list.") and e.endswith("_timers") and not a for e, a in subs), subs)
    for e, _ in subs:
        cli.send_home_assistant_state(e, None, "0")


async def main(host: str, port: int, key: str, answer_url: str) -> int:
    ok = True

    def check(name: str, cond: bool, detail: object = "") -> None:
        nonlocal ok
        print(("ok    " if cond else "FEHLER ") + name + (f" ({detail})" if detail and not cond else ""))
        ok = ok and cond

    cli = APIClient(host, port, None, noise_psk=key, client_info="afterparty-test")
    await cli.connect(login=True)
    info = await cli.device_info()
    flags = info.voice_assistant_feature_flags_compat(cli.api_version)
    check("Geräteinfo", info.name.startswith("afterparty-") and info.mac_address != "", info)
    check("Sprachfunktionen", bool(flags & VoiceAssistantFeature.API_AUDIO) and bool(flags & VoiceAssistantFeature.TIMERS)
          and not flags & VoiceAssistantFeature.SPEAKER, flags)
    # API 1.15 wie in Home Assistant 2026.12: Fähigkeiten beim Verbinden (device_capabilities_compat), Sendspin-Client
    # mit Kennung und Pairing-Token (der Test bildet sendspin-cli nach)
    check("API 1.15", cli.api_version is not None and cli.api_version >= APIVersion(1, 15), cli.api_version)
    caps = await cli.device_capabilities_compat(info)
    check("Fähigkeiten: Sprachfunktionen", caps.voice_assistant.feature_flags == info.voice_assistant_feature_flags, caps)
    check("Fähigkeiten: Sendspin mit Kennung", bool(caps.sendspin.feature_flags & SendspinFeature.PAIRING_TOKEN)
          and caps.sendspin.client_id == "test-client-id", caps.sendspin)
    tok = await cli.sendspin_pairing_token()
    check("Sendspin-Pairing-Token", tok.status == SendspinPairingTokenStatus.OK and tok.token == "test-token", tok.status)
    entities, _ = await cli.list_entities_services()
    by_id = {e.object_id: e for e in entities}
    player = by_id.get("speaker")
    check("Mediaplayer", isinstance(player, MediaPlayerInfo) and any(f.format == "flac" for f in player.supported_formats), player)
    check("Mikrofon-Schalter", isinstance(by_id.get("microphone"), SwitchInfo))
    check("Sender-Auswahl", isinstance(by_id.get("radio_station"), SelectInfo))
    check("Leuchtring", isinstance(by_id.get("light_ring"), LightInfo))
    mic = by_id.get("button_mic")
    check("Taste als Ereignis", isinstance(mic, EventInfo) and "double" in mic.event_types, mic)

    states = {}
    cli.subscribe_states(lambda s: states.__setitem__(s.key, s))
    await asyncio.sleep(0.3)
    check("Zustand Mediaplayer", player.key in states and states[player.key].state == MediaPlayerState.IDLE, states.get(player.key))
    check_updates(cli, by_id, states, check)
    cli.media_player_command(player.key, volume=0.42)

    voice_config_ok(await cli.get_voice_assistant_configuration(5), check)
    await check_timer_list(cli, check)

    started = asyncio.Event()
    audio = []
    phrase = {}

    async def handle_start(conversation_id, flags, audio_settings, wake_word_phrase):
        phrase["p"] = wake_word_phrase
        phrase["vol"] = audio_settings.volume_multiplier
        started.set()
        return 0

    async def handle_audio(data, data2=None):
        audio.append(data)

    async def handle_stop(abort):
        pass

    unsub = cli.subscribe_voice_assistant(handle_start=handle_start, handle_stop=handle_stop, handle_audio=handle_audio)
    await asyncio.sleep(1.0)
    check("kein Ton vor dem Aktivierungswort", not audio, len(audio))
    await asyncio.wait_for(started.wait(), 10)
    check("Anfrage nach dem Wort", phrase.get("p") == "Hey Jarvis" and phrase.get("vol") == 1.0, phrase)
    await asyncio.sleep(0.5)
    check("Ton nach dem Wort", len(audio) > 0, len(audio))
    cli.send_voice_assistant_event(VoiceAssistantEventType.VOICE_ASSISTANT_RUN_START, None)
    cli.send_voice_assistant_event(VoiceAssistantEventType.VOICE_ASSISTANT_STT_END, {"text": "wie spät ist es"})
    await asyncio.sleep(0.3)
    n = len(audio)
    await asyncio.sleep(0.5)
    check("kein Ton nach dem Text", len(audio) == n, len(audio) - n)
    cli.send_voice_assistant_event(VoiceAssistantEventType.VOICE_ASSISTANT_TTS_END, {"url": answer_url})
    cli.send_voice_assistant_event(VoiceAssistantEventType.VOICE_ASSISTANT_RUN_END, None)
    done = await cli.send_voice_assistant_announcement_await_response(answer_url, 10, text="Test")
    check("Durchsage", done.success, done)
    unsub()
    await cli.disconnect()
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(asyncio.run(main(sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4])))

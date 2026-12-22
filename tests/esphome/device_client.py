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


    voice_config_ok(await cli.get_voice_assistant_configuration(5), check)
    await check_timer_list(cli, check)

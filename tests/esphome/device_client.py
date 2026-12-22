async def check_timer_list(cli: APIClient, check) -> None:
    """Abgleich der Timer nach einer Trennung (esphome_timers.go): das Gerät abonniert seine Timer-Liste, wie Home
    Assistant es beim Verbinden anbietet (subscribe_home_assistant_states_and_services), und nimmt ihren Zustand an."""
    subs = []
    cli.subscribe_home_assistant_states(lambda entity_id, attribute: subs.append((entity_id, attribute)))
    await asyncio.sleep(0.3)
    check("Timer-Liste abonniert", any(e.startswith("timer_list.") and e.endswith("_timers") and not a for e, a in subs), subs)
    for e, _ in subs:
        cli.send_home_assistant_state(e, None, "0")


    await check_timer_list(cli, check)

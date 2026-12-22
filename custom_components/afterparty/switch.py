"""Schalter: Mikrofon des Sprachassistenten."""

from __future__ import annotations

from typing import Any

from homeassistant.components.switch import SwitchEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .api import AfterpartyError, NotFound
from .coordinator import AfterpartyConfigEntry, AfterpartyCoordinator
from .entity import AfterpartyEntity, command_error

PARALLEL_UPDATES = 0


async def async_setup_entry(
    hass: HomeAssistant,
    entry: AfterpartyConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Schalter anlegen."""
    async_add_entities([AfterpartyMicSwitch(entry.runtime_data)])


class AfterpartyMicSwitch(AfterpartyEntity, SwitchEntity):
    """An = Mikrofon offen (voice.muted false); setzt den Zustand über /api/voice/mute."""

    _attr_translation_key = "voice_microphone"

    def __init__(self, coordinator: AfterpartyCoordinator) -> None:
        super().__init__(coordinator, "voice_microphone")

    @property
    def is_on(self) -> bool | None:
        voice = self.status.get("voice")
        return None if voice is None else not voice.get("muted", False)

    async def _set(self, on: bool) -> None:
        # Zustand setzen statt umschalten: ein veralteter Zustand in Home Assistant dreht den Schalter nicht um.
        # Ältere Lautsprecher kennen nur das Umschalten (Aktion voice_mute): dann nur senden, wenn er abweicht.
        try:
            await self.coordinator.client.set_voice_muted(not on)
        except NotFound:
            current = self.is_on
            if current is not None and current != on:
                await self._call(self.coordinator.client.action("voice_mute"))
        except AfterpartyError as err:
            raise command_error(err) from err

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self._set(True)

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self._set(False)

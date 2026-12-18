"""Tasten: Briefing, Zuhören, Alles stoppen, Gong (POST /api/action)."""

from __future__ import annotations

from dataclasses import dataclass

from homeassistant.components.button import ButtonEntity, ButtonEntityDescription
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .coordinator import AfterpartyConfigEntry, AfterpartyCoordinator
from .entity import AfterpartyEntity

PARALLEL_UPDATES = 0


@dataclass(frozen=True, kw_only=True)
class AfterpartyButtonDescription(ButtonEntityDescription):
    """Taste mit zugehöriger Aktion."""

    action: str


BUTTONS: tuple[AfterpartyButtonDescription, ...] = (
    AfterpartyButtonDescription(key="briefing", translation_key="briefing", action="briefing"),
    AfterpartyButtonDescription(key="voice", translation_key="voice", action="voice"),
    AfterpartyButtonDescription(key="stop_all", translation_key="stop_all", action="stop_all"),
    AfterpartyButtonDescription(key="chime", translation_key="chime", action="chime"),
)


async def async_setup_entry(
    hass: HomeAssistant,
    entry: AfterpartyConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Tasten anlegen."""
    async_add_entities(AfterpartyButton(entry.runtime_data, d) for d in BUTTONS)


class AfterpartyButton(AfterpartyEntity, ButtonEntity):
    """Eine Aktions-Taste."""

    entity_description: AfterpartyButtonDescription

    def __init__(self, coordinator: AfterpartyCoordinator, description: AfterpartyButtonDescription) -> None:
        super().__init__(coordinator, description.key)
        self.entity_description = description

    async def async_press(self) -> None:
        await self._call(self.coordinator.client.action(self.entity_description.action))

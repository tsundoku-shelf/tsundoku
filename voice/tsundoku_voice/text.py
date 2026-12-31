"""Text preparation shared by the engines."""

import re
import unicodedata

_QUOTES = str.maketrans(
    {"“": '"', "”": '"', "„": '"', "«": '"', "»": '"', "‹": "'", "›": "'", "‘": "'", "’": "'", "‚": "'", "\u00ad": None}
)


def normalise(text: str) -> str:
    """Plain quotes, no soft hyphens, single spaces."""
    return " ".join(unicodedata.normalize("NFC", text).translate(_QUOTES).split())


def speakable(text: str) -> bool:
    return any(c.isalnum() for c in text)


def without_brackets(text: str) -> str:
    """VoxCPM2 reads a leading "(...)" as a description of the voice, so book text has no brackets."""
    text = re.sub(r"\s*[()\[\]（）]\s*", ", ", text)
    text = re.sub(r"(,\s*)+([.!?;:,])", r"\2", text)
    return text.strip(" ,")

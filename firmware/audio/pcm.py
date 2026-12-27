"""Extract the same notification sound used by the macOS app."""

import sys
import wave
from pathlib import Path

with wave.open(sys.argv[1], "rb") as sound:
    if sound.getparams()[:3] != (1, 2, 24000):
        sys.exit("Expected 24 kHz mono 16-bit PCM for the ES8311")
    frames = sound.getnframes()
    samples = sound.readframes(frames)
    if not samples or len(samples) != frames * 2:
        sys.exit("Empty or truncated chime")
    Path(sys.argv[2]).write_bytes(samples)

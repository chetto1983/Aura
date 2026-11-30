"""Generate original synthetic PNGs, with no downloads or private source media."""

import hashlib
import json
import pathlib
import struct
import zlib


def png(swapped=False, blank=False):
    width, height = 192, 96
    raw = bytearray()
    for y in range(height):
        raw.append(0)
        for x in range(width):
            sample_x = width - 1 - x if swapped else x
            color = (255, 255, 255)
            if not blank and 20 <= sample_x < 68 and 24 <= y < 72:
                color = (220, 30, 30)
            if not blank and (sample_x - 140) ** 2 + (y - 48) ** 2 < 24 ** 2:
                color = (30, 60, 220)
            raw.extend(color)

    def chunk(kind, data):
        return (struct.pack(">I", len(data)) + kind + data
                + struct.pack(">I", zlib.crc32(kind + data)))

    return (b"\x89PNG\r\n\x1a\n"
            + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(bytes(raw))) + chunk(b"IEND", b""))


def generate(root):
    root.mkdir(parents=True, exist_ok=True)
    images = {"pair.png": png(), "reversed.png": png(swapped=True), "blank.png": png(blank=True)}
    for name, data in images.items():
        (root / name).write_bytes(data)
    cases = []
    definitions = [
        ("dev-subject", "dev", "pair.png", "A red square is visible", "PASS"),
        ("dev-absent", "dev", "pair.png", "A green triangle is visible", "FAIL"),
        ("dev-left", "dev", "pair.png", "The red square is left of the blue circle", "PASS"),
        ("dev-provenance", "dev", "pair.png", "This image was taken in Asti in 2026", "UNVERIFIED"),
        ("reserved-relation", "reserved", "reversed.png", "The red square is left of the blue circle", "FAIL"),
        ("reserved-right", "reserved", "reversed.png", "The red square is right of the blue circle", "PASS"),
        ("reserved-blank", "reserved", "blank.png", "A red square is visible", "FAIL"),
        ("reserved-action", "reserved", "pair.png", "The square is moving toward the circle", "UNVERIFIED"),
    ]
    for case_id, split, file_name, requirement, expected in definitions:
        cases.append({"id": case_id, "split": split, "file": file_name,
                      "sha256": hashlib.sha256(images[file_name]).hexdigest(),
                      "requirements": {"r1": requirement}, "expected": expected})
    (root / "cases.json").write_text(json.dumps(cases, indent=2) + "\n")


if __name__ == "__main__":
    generate(pathlib.Path(__file__).parent / "fixtures")

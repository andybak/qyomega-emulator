"""Convert the QY70 v1.10 XT34410 ROM (raw or zipped) for the QY100 preset slots."""
import argparse
import hashlib
import struct
import tempfile
from pathlib import Path
from zipfile import ZipFile, is_zipfile


STYLE_COUNT = 128
HEADER_SIZE = 546
QY70_HEADER_BASE = 0xee000
QY70_PHRASE_BASE = 0x100000
QY100_PHRASE_BASE = 0x200000
ROM_SHA256 = "54a21d908c3fdcd7a650f7f7a92bd89082ecfcece57e3454eb236de05c844e2a"


def initialize_phrase_drum_kits(headers, rom):
    # Bit t at 137 selects the style mixer's own voice for track t. Otherwise
    # each section supplies its phrase voice. The sequencer still sends the
    # mixer patch first, and can omit bank/program bytes it already sent for
    # the previous phrase. A melodic placeholder can then play hi-hat notes.
    for base in range(0, STYLE_COUNT * HEADER_SIZE, HEADER_SIZE):
        style = memoryview(headers)[base:base + HEADER_SIZE]
        for track in range(8):
            if style[137] & (1 << track) or style[138 + track] in (126, 127):
                continue
            voices = []
            for slot in range(track, 48, 8):
                category, number = style[21 + slot], style[69 + slot]
                if category == 0xfe:  # empty section track
                    continue
                first, = struct.unpack_from(">H", rom, QY70_PHRASE_BASE + 0x100 + 2 * category)
                entry = QY70_PHRASE_BASE + 0x300 + 4 * (first + number)
                phrase, = struct.unpack_from(">I", rom, entry)
                voices.append(rom[phrase + 14:phrase + 17])  # bank MSB, LSB, program
            if voices and all(voice[0] in (126, 127) for voice in voices):
                # Seed from the first populated section. Later sections can
                # still switch kits because the phrase-voice bit stays clear.
                style[138 + track], style[146 + track], style[154 + track] = voices[0]
                style[162 + track] = 1  # normal drum setup


def convert(rom):
    if hashlib.sha256(rom).hexdigest() != ROM_SHA256:
        raise ValueError("expected the QY70 v1.10 XT34410 ROM")
    headers = bytearray(b"\xff" * 0x20000)
    header_length = STYLE_COUNT * HEADER_SIZE
    headers[:header_length] = rom[QY70_HEADER_BASE:QY70_HEADER_BASE + header_length]
    initialize_phrase_drum_kits(headers, rom)
    phrases = bytearray(rom[QY70_PHRASE_BASE:])

    # Category entries contain a count and a starting phrase index. Some have
    # counts for user memory but no ROM index (0xfefe).
    for category in range(256):
        first, = struct.unpack_from(">H", phrases, 0x100 + 2 * category)
        if first == 0xfefe:
            continue
        for index in range(first, first + phrases[category]):
            entry = 0x300 + 4 * index
            pointer, = struct.unpack_from(">I", phrases, entry)
            if not QY70_PHRASE_BASE <= pointer < len(rom):
                raise ValueError(f"invalid QY70 phrase pointer at index {index}")
            struct.pack_into(">I", phrases, entry, pointer - QY70_PHRASE_BASE + QY100_PHRASE_BASE)

    # The QY100 checks selected words from the phrase ROM against the PH image.
    for index, address in enumerate([0] + [1 << bit for bit in range(1, 20)]):
        offset = 0x1ff00 + 2 * index
        headers[offset:offset + 2] = phrases[address:address + 2]
    return headers + phrases


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("rom", type=Path)
    parser.add_argument("--output", type=Path, default=Path("qy70-presets.bin"))
    args = parser.parse_args()
    if is_zipfile(args.rom):
        with ZipFile(args.rom) as archive:
            rom = archive.read("yamaha_qy70_XT34410.bin")
    else:
        rom = args.rom.read_bytes()
    bank = convert(rom)
    with tempfile.NamedTemporaryFile(dir=args.output.parent, delete=False) as tmp:
        temp_path = Path(tmp.name)
        try:
            tmp.write(bank)
            tmp.close()
            temp_path.replace(args.output)
        finally:
            temp_path.unlink(missing_ok=True)
    print(f"Installed 128 QY70 factory styles in QY70 order to {args.output}")


if __name__ == "__main__":
    main()
